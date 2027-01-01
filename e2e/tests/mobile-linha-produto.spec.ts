import { expect, test, type Locator, type Page, type TestInfo } from "@playwright/test";
import { empresaPorApi } from "./helpers/api-empresa";
import { API_BASE as base } from "./helpers/ambiente";
import { entrar } from "./helpers/empresa";
import { assentar } from "./helpers/esperas";
import { miniatura } from "./helpers/foto";
import { aplicarTema, emTodasAsLarguras, semArrastar, semRolagemLateral } from "./helpers/layout";
import { irAoPasso, montarPedido, noCelular } from "./helpers/pedido-passos";
import { perfil } from "./helpers/perfil";
import { TEMPO } from "./helpers/tempos";
import { centro, dedo } from "./helpers/toque";
import { abrirSecao, linhaDoNumero } from "./helpers/pedido-celular";
import { abrirParteDoItem } from "./helpers/cadastro";

// Linha de produto (26/12/2026, docs/DESIGN-UI.md §2): foto sempre; «Quantidade», «Preço» e «Total» cada um com o título; nunca «×»; número
// nunca cortado. Venda, compra, transferência e app do vendedor (revisão, sugestão e carrinho), mais a miniatura de 40 px nas células de
// tabela e na busca dentro de um modal. Nos perfis de toque e no computador, claro e escuro.

// PNG de 1×1 pixel: basta para o servidor gerar a miniatura
const PNG = Buffer.from("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg==", "base64");
const COM_FOTO = "Cadeira de escritório ergonômica com apoio lombar ajustável";
const SEM_FOTO = "Caneta azul";

/** A gaveta é <aside> no computador e folha (dialog) no toque. */
const gaveta = (page: Page, nome: string) => page.getByRole("dialog", { name: nome }).or(page.getByRole("complementary", { name: nome }));

/** Cada número aparece inteiro: nada cortado dentro da própria caixa nem fora da janela. */
async function numerosInteiros(page: Page, linha: Locator) {
  const largura = page.viewportSize()!.width;
  for (const dd of await linha.getByRole("definition").all()) {
    await dd.scrollIntoViewIfNeeded();
    const m = await dd.evaluate((e) => ({ sobra: e.scrollWidth - e.clientWidth, esq: e.getBoundingClientRect().left, dir: e.getBoundingClientRect().right }));
    expect(m.sobra, `número cortado: ${await dd.innerText()}`).toBeLessThanOrEqual(1);
    expect(m.esq).toBeGreaterThanOrEqual(0);
    expect(m.dir).toBeLessThanOrEqual(largura + 1);
  }
}

/** Captura nos dois temas (vai para o relatório do Playwright); no computador, também em 1920 e 1366 px. */
async function capturar(page: Page, info: TestInfo, nome: string, toque: boolean) {
  await emTodasAsLarguras(
    page,
    async ({ width, tema }) => {
      await assentar(page);
      await info.attach(`${nome}-${width}-${tema}`, { body: await page.screenshot(), contentType: "image/png" });
    },
    toque ? { larguras: [page.viewportSize()!.width], redimensionar: false } : { larguras: [1920, 1366] },
  );
  await aplicarTema(page, "light");
}

/** «Total» ao lado do menos/mais fica na altura dele; quando desce de linha, não guarda o vão de 44 px. */
async function totalSemVao(linha: Locator) {
  const quantidade = (await linha.locator(".lp-col").first().boundingBox())!;
  const total = (await linha.locator(".lp-col.lp-fim").boundingBox())!;
  const valor = (await linha.locator(".lp-col.lp-fim dd").boundingBox())!.height;
  const menosMais = (await linha.locator(".lp-col dd").first().boundingBox())!.height;
  if (total.y >= quantidade.y + quantidade.height - 1) expect(valor, "vão sob o título «Total»").toBeLessThan(32);
  else expect(Math.abs(valor - menosMais), "«Total» desalinhado do menos/mais").toBeLessThanOrEqual(1);
}

async function conferirLinhas(page: Page, lista: Locator, titulos: string[]) {
  const cadeira = lista.locator(".lp").filter({ hasText: COM_FOTO });
  const caneta = lista.locator(".lp").filter({ hasText: SEM_FOTO });
  for (const linha of [cadeira, caneta]) {
    await expect(linha.getByRole("term")).toHaveText(titulos);
    await numerosInteiros(page, linha);
  }
  await expect(cadeira.getByTestId("campo-foto").locator("img")).toBeVisible();
  // sem foto, a caixa continua lá, com o ícone
  await expect(caneta.getByTestId("campo-foto").locator("svg")).toBeVisible();
  await expect(cadeira).toContainText(/R\$\s12\.345,67/);
  await expect(lista).not.toContainText("×");
}

test("linha de produto: foto, títulos e números inteiros em venda, revisão, compra e transferência", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.outro(300_000));
  const { toque } = perfil(info);
  const api = await empresaPorApi(request, { prefixo: "linha", empresa: "Linha de Produto E2E", nome: "Dono Linha", base }, info);
  const { email, get, post, cabecalho } = api;
  const loja = (await get("/lojas"))[0].id;
  const tabela = (await get("/tabelas-preco")).find((t: { padrao: boolean }) => t.padrao).id;
  const unidade = (await get("/unidades")).find((u: { sigla: string }) => u.sigla === "UN").id;
  const produto = (nome: string, valor: string) =>
    post("/produtos", { nome, unidade_id: unidade, custo: "5,00", precos: [{ tabela_id: tabela, valor }], lojas: [{ loja_id: loja, atual: "500" }] });
  const cadeira = await produto(COM_FOTO, "12345.67");
  const caneta = await produto(SEM_FOTO, "27.90");
  const foto = await request.post(`${base}/v1/produtos/${cadeira.id}/fotos`, { headers: cabecalho, multipart: { arquivo: { name: "cadeira.png", mimeType: "image/png", buffer: PNG } } });
  expect(foto.ok(), await foto.text()).toBeTruthy();
  const cliente = `Mercado da Praça ${info.project.name}`;
  const clienteId = (await post("/clientes", { tipo_pessoa: "PF", nome: cliente, documento: "52998224725" })).id;
  const venda = await post("/vendas", { cliente_id: clienteId, data: "2026-12-20", itens: [{ item_id: cadeira.id, quantidade: "1" }, { item_id: caneta.id, quantidade: "30" }] });
  const fornecedor = (await post("/fornecedores", { tipo_pessoa: "PJ", nome: "Móveis Sul", razao_social: "Móveis Sul Ltda", documento: "11444777000161" })).id;
  const situacao = (await get("/situacoes-compra"))[0].id;
  const compra = await post("/compras-produtos", {
    fornecedor_id: fornecedor,
    data_emissao: "2026-12-20",
    situacao_id: situacao,
    itens: [{ item_id: cadeira.id, quantidade: "1", custo_unit: "12345,67" }, { item_id: caneta.id, quantidade: "30", custo_unit: "1,50" }],
  });
  const filial = (await post("/lojas", { nome: "Zona Sul" })).id;
  const transferencia = await post("/transferencias", { loja_origem_id: loja, loja_destino_id: filial, itens: [{ item_id: cadeira.id, quantidade: "1" }, { item_id: caneta.id, quantidade: "30" }] });

  // histórico para a sugestão de pedido: a cadeira e a caneta em dois pedidos e fora do último
  await post("/vendas", { cliente_id: clienteId, data: "2026-12-10", itens: [{ item_id: cadeira.id, quantidade: "1" }, { item_id: caneta.id, quantidade: "30" }] });
  const grampeador = await produto("Grampeador de mesa", "19.90");
  await post("/vendas", { cliente_id: clienteId, data: "2026-12-22", itens: [{ item_id: grampeador.id, quantidade: "1" }] });
  await post("/lista-espera", { cliente_id: clienteId, item_id: cadeira.id, quantidade: "1" });
  const entregador = (await post("/funcionarios", { nome: "Diego Entregas", lojas: [loja], acesso: { permitir: false } })).id;
  const carga = await post("/entregas", { entregador_id: entregador, paradas: [{ pedido_id: venda.id }] });

  await entrar(page, email, { exato: true, titulo: "Dono" });

  // ---- venda ----
  await page.goto(`/vendas/${venda.id}`);
  await abrirSecao(page, info, "Itens");
  const itens = page.locator("ul.lp-lista").first();
  await conferirLinhas(page, itens, ["Quantidade", "Preço", "Total"]);
  await expect(itens.locator(".lp").filter({ hasText: SEM_FOTO })).toContainText(/Quantidade\s*30\s*Preço\s*R\$\s27,90\s*Total\s*R\$\s837,00/);
  await semRolagemLateral(page, { mensagem: "rolagem lateral na venda" });
  await capturar(page, info, "venda", toque);
  await aplicarTema(page, "dark");
  await conferirLinhas(page, itens, ["Quantidade", "Preço", "Total"]);
  await aplicarTema(page, "light");

  // ---- compra (gaveta no computador/tablet; página própria no celular, CEL-10) ----
  await page.goto(`/estoque/compras-produtos?compra=${compra.id}`);
  const gavetaCompra = noCelular(page) ? page.getByTestId("compra-pagina-celular") : gaveta(page, "Compra");
  await conferirLinhas(page, gavetaCompra, ["Quantidade", "Preço", "Total"]);
  await capturar(page, info, "compra", toque);

  // ---- transferência (gaveta) ----
  const cel = perfil(info).celular;
  await page.goto("/estoque/transferencias");
  if (cel) await page.getByRole("button", { name: new RegExp(`Transferência nº ${transferencia.numero}`) }).click();
  else await page.getByRole("button", { name: String(transferencia.numero), exact: true }).click();
  const gavetaTransferencia = cel ? page.getByTestId("folha-transferencia") : gaveta(page, "Transferência");
  const cadeiraTransf = gavetaTransferencia.locator(".lp").filter({ hasText: COM_FOTO });
  await expect(cadeiraTransf.getByRole("term").first()).toHaveText(cel ? "Enviado" : "Quantidade");
  await expect(cadeiraTransf.getByTestId("campo-foto").locator("img")).toBeVisible();
  await numerosInteiros(page, cadeiraTransf);
  await expect(gavetaTransferencia).not.toContainText("×");
  await capturar(page, info, "transferencia", toque);

  // ---- miniatura de 40 px nas tabelas (no celular, cartões ou LinhaProduto nas telas CEL-12) ----
  const celula = (escopo: Locator | Page, nome = COM_FOTO) => escopo.locator(".lp-cel").filter({ hasText: nome }).first();
  await page.goto("/estoque/movimentacoes");
  if (cel) {
    await miniatura(page.getByTestId("movimento").filter({ hasText: COM_FOTO }).first(), "movimentações");
    await miniatura(page.getByTestId("movimento").filter({ hasText: SEM_FOTO }).first(), "movimentações, sem foto", false);
  } else {
    await miniatura(celula(page), "movimentações");
    await miniatura(celula(page, SEM_FOTO), "movimentações, sem foto", false);
    // o grupo fica embaixo do nome, não colado nele
    const nomeEGrupo = celula(page).locator(".cell-name");
    const doNome = (await nomeEGrupo.locator("b").boundingBox())!;
    const doGrupo = (await nomeEGrupo.locator("small").boundingBox())!;
    expect(doGrupo.y, "grupo colado no nome").toBeGreaterThanOrEqual(doNome.y + doNome.height - 1);
    // na tabela do tablet a foto não encosta na borda da linha
    const naTabela = page.locator("td").filter({ has: page.locator(".lp-cel") }).filter({ hasText: COM_FOTO }).first();
    if (toque && (await naTabela.count())) {
      const linha = (await naTabela.boundingBox())!;
      const foto = (await naTabela.getByTestId("campo-foto").boundingBox())!;
      expect(foto.y - linha.y, "foto encostada em cima").toBeGreaterThanOrEqual(5);
      expect(linha.y + linha.height - (foto.y + foto.height), "foto encostada embaixo").toBeGreaterThanOrEqual(5);
    }
  }
  await semRolagemLateral(page, { mensagem: "rolagem lateral nas movimentações" });
  await capturar(page, info, "movimentacoes", toque);
  await page.goto(`/estoque/compras-produtos/${compra.id}/editar`);
  await miniatura(celula(page), "edição da compra");
  await capturar(page, info, "compra-edicao", toque);
  await page.goto("/itens/produtos");
  if (noCelular(page)) {
    const prod = page.getByTestId("produto-grupo-item").filter({ hasText: COM_FOTO });
    await expect(prod.getByTestId("campo-foto").locator("img")).toBeVisible();
    await expect(prod.getByRole("term")).toHaveText(["Preço", "Estoque"]);
  } else {
    const produtoNaLista = page.locator(".prod").filter({ hasText: COM_FOTO });
    await miniatura(produtoNaLista, "lista de produtos");
  }
  await capturar(page, info, "produtos", toque);
  await page.goto("/estoque/lista-espera");
  if (cel) {
    await expect(page.getByTestId("espera-linha").filter({ hasText: COM_FOTO }).first().getByTestId("campo-foto").locator("img")).toBeVisible();
  } else {
    await miniatura(celula(page), "lista de espera");
  }
  if (toque) await semArrastar(page.getByTestId("espera-cancelar").first(), "lista de espera");
  await capturar(page, info, "lista-espera", toque);
  await page.goto(`/imprimir/separacao?id=${carga.id}&formato=a4`);
  await miniatura(celula(page.getByTestId("lista-separacao")), "lista de separação");
  await semRolagemLateral(page, { mensagem: "rolagem lateral na lista de separação" });
  await capturar(page, info, "separacao", toque);

  // ---- busca de produto dentro de um modal (promoção) e a linha do produto escolhido ----
  await page.goto("/itens/promocoes");
  await page.getByTestId("nova-promocao").click();
  const rotuloBusca = "Buscar produto por nome ou código";
  if (toque) await page.getByRole("button", { name: rotuloBusca }).click();
  await page.locator(`input[aria-label="${rotuloBusca}"]`).fill("Cadeira");
  const opcao = page.getByRole("option").filter({ hasText: COM_FOTO });
  await miniatura(opcao, "busca no modal");
  await capturar(page, info, "busca-no-modal", toque);
  await opcao.click();
  const alvo = page.getByTestId("promo-alvo").filter({ hasText: COM_FOTO });
  await expect(alvo.getByTestId("campo-foto").locator("img")).toBeVisible();

  // ---- prévia rápida, devolução e itens do formulário de venda ----
  const outra = await post("/vendas", { cliente_id: clienteId, data: "2026-12-01", itens: [{ item_id: cadeira.id, quantidade: "2" }, { item_id: caneta.id, quantidade: "3" }] });
  const dev = await post("/devolucoes", { pedido_id: outra.id, tipo: "devolucao", destino: "vale", itens: [{ ordem: 1, quantidade: "1" }, { ordem: 2, quantidade: "2" }] });
  // as vendas do roteiro são de dezembro de 2026; sem o período, a lista abre no mês atual
  await page.goto("/vendas?de=2026-12-01&ate=2026-12-31");
  if (perfil(info).celular) {
    // no celular a prévia abre segurando a linha
    const t = await dedo(page, await centro(linhaDoNumero(page, venda.numero_venda)));
    await t.inicio();
    await expect(page.getByTestId("previa-rapida")).toBeVisible();
    await t.solta();
    await t.fecha();
  } else if (toque) await page.getByRole("button", { name: `Prévia rápida do nº ${venda.numero_venda}` }).click();
  else await page.getByTestId(`previa-gatilho-${venda.numero_venda}`).hover();
  const linhaPrevia = page.getByTestId("previa-rapida").locator(".lp").filter({ hasText: COM_FOTO });
  await expect(linhaPrevia.getByRole("term")).toHaveText(["Quantidade", "Preço", "Total"]);
  await expect(linhaPrevia.getByTestId("campo-foto").locator("img")).toBeVisible();
  await numerosInteiros(page, linhaPrevia);
  await capturar(page, info, "previa", toque);
  await page.goto("/vendas/devolucoes");
  await page
    .getByRole("button", { name: `Ver devolução nº ${dev.codigo}` })
    .or(page.getByTestId("linha-devolucao").filter({ hasText: `Nº ${dev.codigo}` }).getByRole("button"))
    .first()
    .click();
  const linhaDevolucao = page.locator(".lp").filter({ hasText: COM_FOTO });
  await expect(linhaDevolucao.getByRole("term")).toHaveText(["Quantidade", "Preço", "Total"]);
  await expect(linhaDevolucao.locator("img")).toBeVisible();
  await numerosInteiros(page, linhaDevolucao);
  await capturar(page, info, "devolucao-detalhe", toque);
  await page.goto("/vendas/devolucoes/nova");
  await page.getByTestId("numero-venda").fill(String(venda.numero_venda));
  await page.getByTestId("buscar-venda").click();
  const linhaAssist = page.locator(".lp-cel, li.lp").filter({ hasText: COM_FOTO }).first();
  await miniatura(linhaAssist, "assistente de devolução");
  // o botão «Tudo» fica dentro do cartão (no celular) ou da linha da tabela
  const tudo = page.getByRole("button", { name: `Devolver tudo de ${COM_FOTO}` });
  await tudo.scrollIntoViewIfNeeded();
  const botao = (await tudo.boundingBox())!;
  const linhaDoBotao = (await page.locator("tr, article.lista-cartao, li.lp").filter({ has: tudo }).boundingBox())!;
  expect(botao.x + botao.width, "«Tudo» saiu da linha").toBeLessThanOrEqual(linhaDoBotao.x + linhaDoBotao.width + 1);
  if (toque) await semArrastar(tudo, "assistente de devolução");
  await linhaAssist.scrollIntoViewIfNeeded();
  await capturar(page, info, "devolucao-assistente", toque);
  await page.goto(`/vendas/${venda.id}/editar`);
  await expect(page.getByRole("heading").first()).toBeVisible();
  await assentar(page);
  if (await page.getByTestId("passo-2").count()) await irAoPasso(page, 2);
  await miniatura(celula(page), "itens do formulário de venda");
  const atualizar = page.getByTestId("salvar-pedido");
  expect(await atualizar.evaluate((e) => e.scrollWidth - e.clientWidth), "«Atualizar» estoura o botão").toBeLessThanOrEqual(1);
  await celula(page).scrollIntoViewIfNeeded();
  await capturar(page, info, "venda-formulario", toque);

  // ---- revisão do vendedor ----
  await montarPedido(page, cliente, COM_FOTO);
  const revisao = page.locator("ul.lp-lista").first();
  const linhaRevisao = revisao.locator(".lp").filter({ hasText: COM_FOTO });
  await expect(linhaRevisao.getByRole("term")).toHaveText(["Quantidade", "Preço", "Total"]);
  await expect(linhaRevisao.getByTestId("campo-foto").locator("img")).toBeVisible();
  await expect(linhaRevisao).toContainText(/R\$\s12\.345,67/);
  await numerosInteiros(page, linhaRevisao);
  await expect(revisao).not.toContainText("×");
  await semRolagemLateral(page, { mensagem: "rolagem lateral na revisão do pedido" });
  await capturar(page, info, "revisao-vendedor", toque);

  // ---- sugestão de pedido ----
  // no celular (CEL-05) a sugestão fica na folha dos itens, aberta pelo carrinho do topo
  if (noCelular(page)) await page.getByRole("button", { name: /^Itens do pedido/ }).first().click();
  else await page.getByRole("link", { name: "Editar", exact: true }).click();
  await page.getByTestId("campo-sugestao-link").click();
  const sugestoes = page.getByTestId("sugestao-lista");
  const sugerida = (nome: string) => sugestoes.getByTestId("sugestao-item").filter({ hasText: nome });
  await conferirSugestao(sugerida(COM_FOTO), "img");
  await conferirSugestao(sugerida(SEM_FOTO), "svg");
  await expect(sugestoes).not.toContainText("×");
  await semRolagemLateral(page, { mensagem: "rolagem lateral na sugestão" });
  await capturar(page, info, "sugestao", toque);
  // sem quantidade marcada: só o preço, com «Adicionar»
  await sugerida(COM_FOTO).getByRole("button", { name: `Menos ${COM_FOTO}` }).click();
  await expect(sugerida(COM_FOTO).getByRole("term")).toHaveText(["Preço"]);
  await sugerida(COM_FOTO).getByRole("button", { name: `Adicionar ${COM_FOTO}` }).click();
  await conferirSugestao(sugerida(COM_FOTO), "img");
  await page.getByTestId("sugestao-adicionar").click();

  // ---- carrinho do vendedor ----
  if (noCelular(page)) await page.getByRole("button", { name: /^Itens do pedido/ }).first().click();
  const carrinho = page.getByRole("list", { name: "Linhas do pedido" });
  await conferirCarrinho(carrinho);
  await semRolagemLateral(page, { mensagem: "rolagem lateral no carrinho" });
  await capturar(page, info, "carrinho", toque);
  // tablet deitado: o mesmo pedido fixo ao lado do catálogo
  await page.getByTestId("campo-mais-produtos").click();
  await expect(page).toHaveURL(/\/campo$/);
  if (await page.locator(".campo.cp-duas").count()) {
    await conferirCarrinho(page.locator(".cp-painel").getByRole("list", { name: "Linhas do pedido" }));
    await capturar(page, info, "carrinho-painel", toque);
  }

  async function conferirSugestao(linha: Locator, imagem: "img" | "svg") {
    await expect(linha.getByRole("term")).toHaveText(["Quantidade", "Preço", "Total"]);
    await expect(linha.getByTestId("campo-foto").locator(imagem)).toBeVisible();
    await numerosInteiros(page, linha);
    await totalSemVao(linha);
  }
  async function conferirCarrinho(lista: Locator) {
    for (const [nome, imagem] of [[COM_FOTO, "img"], [SEM_FOTO, "svg"]] as const) {
      const linha = lista.getByTestId("campo-linha").filter({ hasText: nome });
      await expect(linha.getByRole("term")).toHaveText(["Quantidade", "Preço", "Total"]);
      await expect(linha.getByTestId("campo-foto").locator(imagem)).toBeVisible();
      await numerosInteiros(page, linha);
      await totalSemVao(linha);
    }
    await expect(lista).not.toContainText("×");
  }
});

test("linha de produto: composição do kit com a foto na busca e na linha", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.outro(120_000));
  const { toque } = perfil(info);
  const api = await empresaPorApi(request, { prefixo: "linha-kit", empresa: "Kit Linha E2E", nome: "Dono Kit", base }, info);
  const { email, get, post, cabecalho } = api;
  const loja = (await get("/lojas"))[0].id;
  const tabela = (await get("/tabelas-preco")).find((t: { padrao: boolean }) => t.padrao).id;
  const unidade = (await get("/unidades")).find((u: { sigla: string }) => u.sigla === "UN").id;
  const produto = (nome: string, extra: object = {}) =>
    post("/produtos", { nome, unidade_id: unidade, custo: "5,00", precos: [{ tabela_id: tabela, valor: "27.90" }], lojas: [{ loja_id: loja, atual: "500" }], ...extra });
  const cadeira = await produto(COM_FOTO);
  const caneta = await produto(SEM_FOTO);
  const foto = await request.post(`${base}/v1/produtos/${cadeira.id}/fotos`, { headers: cabecalho, multipart: { arquivo: { name: "cadeira.png", mimeType: "image/png", buffer: PNG } } });
  expect(foto.ok(), await foto.text()).toBeTruthy();
  const kit = await produto("Kit escritório", { possui_composicao: true, componentes: [{ item_id: caneta.id, quantidade: "2" }] });

  await entrar(page, email, { exato: true, titulo: "Dono" });
  await page.goto(`/itens/produtos/${kit.id}/editar`);
  await abrirParteDoItem(page, "Composição"); // CEL-09B: no celular o cadastro é em partes
  const linhas = page.getByTestId("kit-componente");
  await expect(linhas.filter({ hasText: SEM_FOTO }).getByTestId("campo-foto").locator("svg")).toBeVisible();

  const rotuloBusca = "Adicionar componente";
  if (toque) await page.getByRole("button", { name: rotuloBusca }).click();
  await page.locator(`input[aria-label="${rotuloBusca}"]`).fill("Cadeira");
  const opcao = page.getByRole("option").filter({ hasText: COM_FOTO });
  await miniatura(opcao, "busca de componente");
  await capturar(page, info, "kit-busca", toque);
  await opcao.click();

  const linha = linhas.filter({ hasText: COM_FOTO });
  await expect(linha.getByRole("term")).toHaveText(["Quantidade"]);
  await expect(linha.getByTestId("campo-foto").locator("img")).toBeVisible();
  await linha.getByRole("textbox", { name: `Quantidade de ${COM_FOTO}` }).fill("3");
  await expect(page.locator("#s-kit")).not.toContainText("×");
  await semRolagemLateral(page, { mensagem: "rolagem lateral na composição do kit" });
  await linha.scrollIntoViewIfNeeded();
  await capturar(page, info, "kit-composicao", toque);
  const salvar = page.getByRole("button", { name: /Salvar produto/ }).first();
  await expect(salvar).not.toHaveAttribute("aria-disabled", "true"); // CEL-09B: o rodapé do celular ignora o toque logo depois de aparecer (toque duplo)
  await salvar.dispatchEvent("click"); // a barra fixa do computador e do tablet não estabiliza para o clique do mouse
  await expect
    .poll(async () => (await get(`/produtos/${kit.id}`)).componentes.map((c: { item_id: string; quantidade: string }) => [c.item_id, Number(c.quantidade)]).sort())
    .toEqual([[caneta.id, 2], [cadeira.id, 3]].sort());
});
