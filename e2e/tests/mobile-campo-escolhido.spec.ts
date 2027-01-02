import { conferirAlturaDeToque } from "./helpers/layout";
import { expect, test, type Locator, type Page } from "@playwright/test";
import { empresaPorApi } from "./helpers/api-empresa";
import { caixaBusca, campoBusca, escolherOpcaoToque } from "./helpers/campos";
import { entrar } from "./helpers/empresa";
import { API_BASE as base } from "./helpers/ambiente";
import { contaBancaria, formaDePagamento, planoDeContas } from "./helpers/financeiro-api";
import { irAoPasso } from "./helpers/pedido-passos";
import { perfil } from "./helpers/perfil";
import { TEMPO } from "./helpers/tempos";
import { DIA_FISCAL, MEIO_DIA_FISCAL, somarDias } from "./datas";
import { abrirFiltros, aplicarFiltros, botaoDosFiltros, reabrirFiltros } from "./helpers/pedido-celular";
import { abrirFiltrosFin } from "./helpers/financeiro-celular";
import { ehCelular } from "./helpers/navegacao";
import { botaoMaisDaLista, itemDoMais, abrirParteDoItem } from "./helpers/cadastro";

// TEST-130: ninguém clicava nos botões que desfazem a escolha de uma busca. Este spec escolhe, confere o nome, aperta o botão («Limpar…» ou
// «Trocar…») e confere que a busca voltou e que o que dependia da escolha foi limpo. Cobre os dois componentes: `CampoEscolhido`
// (campo só de leitura com o botão ao lado: Vendas e Compras) e `EntidadeEscolhida` (o chip de quem paga ou recebe: Financeiro). Prende o
// comportamento de hoje, que o DUP-265 não pode mudar (por isso o último teste prende também a lista de espera e o item alternativo, que ainda têm o campo escrito à mão). No computador e em todos os perfis de toque; o perfil vem do toque e da janela.
// Datas fixas (QUAL-58): o relógio do navegador fica no dia fiscal e os documentos nascem nele.

const run = Date.now().toString(36);

/** Alvo de toque do botão que desfaz: 44 px (com a tolerância de `helpers/layout.ts`), só nos perfis de toque. */
async function alvoDeToque(botao: Locator, toque: boolean) {
  if (!toque) return;
  const caixa = (await botao.boundingBox())!;
  conferirAlturaDeToque(caixa.height, "altura do botão");
  conferirAlturaDeToque(caixa.width, "largura do botão");
}

/** `CampoEscolhido`: o campo só de leitura com o nome e o botão. Desfaz e confere que a busca voltou, sem o nome. */
async function desfazCampo(page: Page, toque: boolean, { campo, busca = campo, rotulo, nome, dentro = page }: { campo: string; busca?: string; rotulo: string; nome: string; dentro?: Page | Locator }) {
  // `campo`: o nome do campo só de leitura; `busca`: o nome da busca que volta no lugar dele (quase sempre o mesmo, menos nos filtros e no vale)
  const lido = dentro.getByRole("textbox", { name: campo, exact: true });
  await expect(lido).toHaveValue(nome);
  const botao = dentro.getByRole("button", { name: rotulo, exact: true });
  await expect(botao).toBeVisible();
  await alvoDeToque(botao, toque);
  await botao.click();
  await expect(botao).toHaveCount(0);
  await expect(campoBusca(page, toque, busca, dentro)).toBeVisible();
  if (!toque) await expect(campoBusca(page, toque, busca, dentro)).toHaveValue(""); // no computador a busca é a caixa vazia
  else await expect(lido).toHaveCount(0); // no toque a busca é um botão: o campo de leitura saiu
}

/** `EntidadeEscolhida`: o chip do Financeiro. Escolhe na busca, confere o nome, desfaz e confere que a busca voltou. */
async function escolheEDesfazEntidade(page: Page, toque: boolean, grupo: Locator, { tipo, termo, nome, rotulo }: { tipo: string; termo: string; nome: string; rotulo: string }) {
  const busca = `Buscar ${tipo}`;
  await escolherOpcaoToque(page, toque, busca, termo, nome);
  await expect(grupo.locator(".chip")).toContainText(nome);
  const botao = grupo.getByRole("button", { name: rotulo, exact: true });
  await expect(botao).toBeVisible();
  await alvoDeToque(botao, toque);
  await botao.click();
  await expect(botao).toHaveCount(0);
  await expect(grupo.locator(".chip")).toHaveCount(0);
  await expect(campoBusca(page, toque, busca, grupo)).toBeVisible();
}

const grupoDe = (page: Page, nome: string | RegExp) => page.getByRole("group", { name: nome });

test("campo escolhido em Vendas: limpar no vale e nos filtros, trocar a transportadora e venda travada sem o botão", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.varredura);
  await page.clock.setFixedTime(MEIO_DIA_FISCAL);
  const { toque } = perfil(info);
  const sufixo = `${run}${info.project.name.slice(-4)}`.replace(/[^a-z0-9]/gi, "");
  const { email, get, post } = await empresaPorApi(request, { prefixo: "campoesc", empresa: `Campo Escolhido ${sufixo}`, nome: "Dono Campo", base }, info);
  const loja = (await get("/lojas"))[0].id as string;
  const tabela = ((await get("/tabelas-preco")) as { id: string; padrao: boolean }[]).find((t) => t.padrao)!.id;
  const forma = ((await get("/formas-pagamento")) as { id: string }[])[0]!.id;
  const nomeA = `Cliente Alfa ${sufixo}`;
  const nomeB = `Cliente Beta ${sufixo}`;
  const itemA = `Produto Alfa ${sufixo}`;
  const itemB = `Produto Beta ${sufixo}`;
  const transp = `Transportadora Esc ${sufixo}`;
  const clienteA = (await post("/clientes", { tipo_pessoa: "PF", nome: nomeA })).id as string;
  const clienteB = (await post("/clientes", { tipo_pessoa: "PF", nome: nomeB })).id as string;
  const produto = async (nome: string) => (await post("/produtos", { nome, custo: "3,00", precos: [{ tabela_id: tabela, valor: "10.00" }], lojas: [{ loja_id: loja, atual: "500" }] })).id as string;
  const idA = await produto(itemA);
  const idB = await produto(itemB);
  const transportadora = (await post("/transportadoras", { tipo_pessoa: "PJ", nome: transp })).id as string;
  const venda = (cliente: string, item: string) => ({ cliente_id: cliente, data: DIA_FISCAL, itens: [{ item_id: item, quantidade: "1" }], parcelas: [{ vencimento: DIA_FISCAL, valor: "10,00", forma_id: forma }] });
  const vendaA = (await post("/vendas", { ...venda(clienteA, idA), transportadora_id: transportadora })).id as string;
  await post("/vendas", venda(clienteB, idB));
  const orcamento = (await post("/orcamentos", { cliente_id: clienteA, data: DIA_FISCAL, itens: [{ item_id: idA, quantidade: "1" }], transportadora_id: transportadora })).id as string;

  await entrar(page, email, { exato: true, aguardarSaida: true });

  // ---- Vale-compra: «Limpar cliente» devolve a busca ----
  await page.goto("/vendas/vale-compras");
  await page.getByTestId("novo-vale").click();
  const vale = page.getByRole("dialog", { name: "Novo vale-compra" });
  await expect(vale).toBeVisible();
  await escolherOpcaoToque(page, toque, "Cliente", nomeA.slice(0, 14), nomeA);
  await desfazCampo(page, toque, { campo: "Cliente do vale", busca: "Cliente", rotulo: "Limpar cliente", nome: nomeA, dentro: vale });
  // a busca volta a funcionar: outro cliente entra no lugar
  await escolherOpcaoToque(page, toque, "Cliente", nomeB.slice(0, 14), nomeB);
  await expect(vale.getByRole("textbox", { name: "Cliente do vale", exact: true })).toHaveValue(nomeB);

  // ---- Lista de vendas: os filtros por cliente e por item, e a lista que acompanha ----
  await page.goto("/vendas");
  await expect(page.getByTestId("linha-venda")).toHaveCount(2);
  await abrirFiltros(page, info);
  await escolherOpcaoToque(page, toque, "Cliente", nomeA.slice(0, 14), nomeA);
  await aplicarFiltros(page, info);
  await expect(page.getByTestId("linha-venda")).toHaveCount(1);
  await expect(page.getByTestId("linha-venda")).toContainText(nomeA);
  await expect(botaoDosFiltros(page, info, 1)).toBeVisible();
  await reabrirFiltros(page, info);
  await desfazCampo(page, toque, { campo: "Cliente do filtro", busca: "Cliente", rotulo: "Limpar cliente", nome: nomeA });
  await aplicarFiltros(page, info);
  await expect(page.getByTestId("linha-venda")).toHaveCount(2);
  await expect(botaoDosFiltros(page, info)).toBeVisible(); // sem o contador do filtro

  await reabrirFiltros(page, info);
  await escolherOpcaoToque(page, toque, "Produto ou serviço", itemB.slice(0, 14), itemB);
  await aplicarFiltros(page, info);
  await expect(page.getByTestId("linha-venda")).toHaveCount(1);
  await expect(page.getByTestId("linha-venda")).toContainText(nomeB);
  await reabrirFiltros(page, info);
  await desfazCampo(page, toque, { campo: "Item do filtro", busca: "Produto ou serviço", rotulo: "Limpar item", nome: itemB });
  await aplicarFiltros(page, info);
  await expect(page.getByTestId("linha-venda")).toHaveCount(2);

  // ---- Orçamento (editável): «Trocar transportadora» devolve a busca e a troca vale ----
  await page.goto(`/orcamentos/${orcamento}/editar`);
  await irAoPasso(page, 2);
  await desfazCampo(page, toque, { campo: "Transportadora", rotulo: "Alterar transportadora", nome: transp });
  await escolherOpcaoToque(page, toque, "Transportadora", transp.slice(0, 14), transp);
  await expect(page.getByRole("textbox", { name: "Transportadora", exact: true })).toHaveValue(transp);

  // ---- Venda travada (concretizada): mostra a transportadora, sem o botão que desfaz ----
  await page.goto(`/vendas/${vendaA}/editar`);
  await expect(page.getByTestId("aviso-travado")).toBeVisible();
  await irAoPasso(page, 2);
  await expect(page.getByRole("textbox", { name: "Transportadora", exact: true })).toHaveValue(transp);
  await expect(page.getByRole("button", { name: "Alterar transportadora" })).toHaveCount(0);
});

test("campo escolhido em Compras: trocar fornecedor e transportadora devolve a busca", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.medio);
  await page.clock.setFixedTime(MEIO_DIA_FISCAL);
  const { toque, celular } = perfil(info);
  const sufixo = `${run}${info.project.name.slice(-4)}`.replace(/[^a-z0-9]/gi, "");
  const { email, get, post } = await empresaPorApi(request, { prefixo: "campocmp", empresa: `Campo Compras ${sufixo}`, nome: "Dono Compras", base }, info);
  const forn = `Fornecedor Esc ${sufixo}`;
  const transp = `Transportadora Cmp ${sufixo}`;
  await post("/fornecedores", { tipo_pessoa: "PJ", nome: forn, razao_social: `${forn} Ltda`, documento: "04221987000125", email: "forn.esc@nitrous.test" });
  await post("/transportadoras", { tipo_pessoa: "PJ", nome: transp });
  const produto = `Produto Esc ${sufixo}`;
  if (celular) {
    const [loja] = await get("/lojas");
    await post("/produtos", { nome: produto, custo: "10", lojas: [{ loja_id: loja.id, atual: "0" }] });
  }

  await entrar(page, email, { exato: true, aguardarSaida: true });
  await page.goto("/estoque/compras-produtos/nova");

  await escolherOpcaoToque(page, toque, "Fornecedor", forn.slice(0, 14), forn);
  await desfazCampo(page, toque, { campo: "Fornecedor", rotulo: "Alterar fornecedor", nome: forn });
  await escolherOpcaoToque(page, toque, "Fornecedor", forn.slice(0, 14), forn); // a busca funciona de novo
  await expect(page.getByRole("textbox", { name: "Fornecedor", exact: true })).toHaveValue(forn);

  // CEL-10: no celular a transportadora fica na etapa de pagamento, depois de um item
  if (celular) {
    const continuar = page.getByRole("button", { name: "Continuar", exact: true });
    await continuar.click();
    await escolherOpcaoToque(page, toque, "Buscar produto por nome, código ou leitor", produto.slice(0, 14), new RegExp(produto));
    await expect(page.getByLabel(`Quantidade de ${produto}`)).toBeVisible();
    await continuar.click();
  }
  await escolherOpcaoToque(page, toque, "Transportadora", transp.slice(0, 14), transp);
  await desfazCampo(page, toque, { campo: "Transportadora", rotulo: "Alterar transportadora", nome: transp });
  if (celular) {
    const voltar = page.getByRole("button", { name: "Voltar", exact: true });
    await voltar.click();
    await expect(page.getByText(/Etapa 2 de 4/)).toBeVisible();
    await voltar.click();
  }
  await expect(page.getByRole("textbox", { name: "Fornecedor", exact: true })).toHaveValue(forn); // desfazer um não mexe no outro
});

test("campo escolhido no Financeiro: limpar e trocar quem paga ou recebe, e o que depende da escolha", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.varredura);
  await page.clock.setFixedTime(MEIO_DIA_FISCAL);
  const { toque, celular } = perfil(info);
  const sufixo = `${run}${info.project.name.slice(-4)}`.replace(/[^a-z0-9]/gi, "");
  const { email, get, post } = await empresaPorApi(request, { prefixo: "campofin", empresa: `Campo Financeiro ${sufixo}`, nome: "Dono Financeiro", base }, info);
  const cliente = `Cliente Fin ${sufixo}`;
  const forn = `Fornecedor Fin ${sufixo}`;
  const clienteId = (await post("/clientes", { tipo_pessoa: "PF", nome: cliente })).id as string;
  const fornId = (await post("/fornecedores", { tipo_pessoa: "PF", nome: forn })).id as string;
  const competencia = DIA_FISCAL.slice(0, 7) + "-01";
  const vence = somarDias(DIA_FISCAL, 30);
  const conta = {
    competencia,
    forma_pagamento_id: await formaDePagamento({ get }, "boleto"),
    conta_bancaria_id: await contaBancaria({ get }),
    vencimento: vence,
  };
  const receber = await post("/financeiro/contas-a-receber", { ...conta, descricao: "Venda esc", valor: "1.000,00", pessoa_id: clienteId, plano_conta_id: await planoDeContas({ get }, "receita") });
  await post("/financeiro/contas-a-pagar", { ...conta, descricao: "Compra esc", valor: "600,00", pessoa_id: fornId, plano_conta_id: await planoDeContas({ get }, "tributos") });
  const numeroCheque = `E${run}`;
  await post("/financeiro/cheques", { cliente_id: clienteId, lancamento_id: receber.id, numero: numeroCheque, banco: "341", agencia: "0712", conta: "45678-9", emitente: `Emitente ${sufixo}`, valor: "400,00", bom_para: somarDias(DIA_FISCAL, 20) });

  await entrar(page, email, { exato: true, aguardarSaida: true });

  // Cada tela: o grupo do campo, a busca, o texto do botão e o que ele desfaz.
  const clienteBusca = { tipo: "cliente", termo: cliente.slice(0, 14), nome: cliente };
  const fornBusca = { tipo: "fornecedor", termo: forn.slice(0, 14), nome: forn };

  // Boletos: busca avançada (no celular, folha «Filtros»), «Limpar»
  await page.goto("/financeiro/boletos");
  if (perfil(info).celular) await page.getByRole("button", { name: /^Filtros/ }).click();
  else await page.getByRole("button", { name: "Busca avançada", exact: true }).click();
  await escolheEDesfazEntidade(page, toque, grupoDe(page, /^Cliente$/), { ...clienteBusca, rotulo: "Limpar" });

  // Remessa de boletos: «Limpar cliente»
  await page.goto("/financeiro/boletos/remessa");
  await escolheEDesfazEntidade(page, toque, grupoDe(page, /^Cliente$/), { ...clienteBusca, rotulo: "Limpar cliente" });

  // Contas a pagar: busca avançada pelo fornecedor, «Limpar»
  await page.goto("/financeiro/contas-a-pagar");
  await abrirFiltrosFin(page, info);
  await escolheEDesfazEntidade(page, toque, grupoDe(page, /^Fornecedor$/), { ...fornBusca, rotulo: "Limpar" });

  // Nova conta a pagar (formulário): «Trocar»
  await page.goto("/financeiro/contas-a-pagar/novo");
  await escolheEDesfazEntidade(page, toque, grupoDe(page, /^Selecione um fornecedor/), { ...fornBusca, rotulo: "Alterar" });

  // Contas fixas: «Trocar»
  await page.goto("/financeiro/contas-fixas");
  await page.getByTestId("nova-fixa").click();
  await escolheEDesfazEntidade(page, toque, grupoDe(page, /^Fornecedor/), { ...fornBusca, rotulo: "Alterar" });

  // Adiantamentos: «Trocar fornecedor»
  await page.goto("/financeiro/adiantamentos");
  await escolheEDesfazEntidade(page, toque, grupoDe(page, /^Fornecedor( \*)?$/), { ...fornBusca, rotulo: "Alterar fornecedor" });

  // Cheques, novo cheque: «Trocar cliente» limpa a parcela escolhida
  await page.goto("/financeiro/cheques");
  await expect(page.getByText(`nº ${numeroCheque}`).first()).toBeVisible();
  await page.getByTestId("novo-cheque").click();
  const parcela = page.getByTestId("cheque-parcela");
  await expect(parcela).toBeDisabled();
  const novo = grupoDe(page, /^Cliente( \*)?$/);
  await escolherOpcaoToque(page, toque, "Buscar cliente", clienteBusca.termo, cliente);
  await expect(parcela).toBeEnabled();
  await parcela.selectOption({ index: 1 });
  await expect(parcela).not.toHaveValue("");
  const trocarCliente = novo.getByRole("button", { name: "Alterar cliente", exact: true });
  await alvoDeToque(trocarCliente, toque);
  await trocarCliente.click();
  await expect(novo.locator(".chip")).toHaveCount(0);
  await expect(parcela).toHaveValue("");
  await expect(parcela).toBeDisabled();
  await page.keyboard.press("Escape");
  await expect(parcela).toBeHidden();

  // Cheques, repassar: «Trocar fornecedor» limpa a conta a pagar escolhida
  await page.getByTestId("busca-cheque").fill(numeroCheque);
  await expect(page.getByTestId(celular ? "linha-cheque" : "acoes-cheque")).toHaveCount(1);
  await page.getByTestId(celular ? "linha-cheque" : "acoes-cheque").click();
  await page.getByTestId("cheque-repassar").click();
  const contaPagar = page.getByTestId("cheque-conta-pagar");
  await expect(contaPagar).toBeDisabled();
  const repasse = grupoDe(page, /^Fornecedor( \*)?$/);
  await escolherOpcaoToque(page, toque, "Buscar fornecedor", fornBusca.termo, forn);
  await expect(contaPagar).toBeEnabled();
  await contaPagar.selectOption({ index: 1 });
  await expect(contaPagar).not.toHaveValue("");
  const trocarForn = repasse.getByRole("button", { name: "Alterar fornecedor", exact: true });
  await alvoDeToque(trocarForn, toque);
  await trocarForn.click();
  await expect(repasse.locator(".chip")).toHaveCount(0);
  await expect(contaPagar).toHaveValue("");
  await expect(contaPagar).toBeDisabled();
});

test("campo escolhido no Estoque: trocar o cliente da espera, limpar os filtros da lista de espera e trocar o item alternativo", async ({ page, request }, info) => {
  // DUP-265: estas três telas usam o `CampoEscolhido` (`espera-cli` e `inbtn`); o teste prende o que elas fazem, a lista de espera e o item alternativo ficam como eram
  test.setTimeout(TEMPO.fluxoLongo);
  const { toque } = perfil(info);
  const sufixo = `${run}${info.project.name.slice(-4)}`.replace(/[^a-z0-9]/gi, "");
  const { email, get, post } = await empresaPorApi(request, { prefixo: "campoest", empresa: `Campo Estoque ${sufixo}`, nome: "Dono Estoque", base }, info);
  const loja = (await get("/lojas"))[0].id as string;
  const unidade = (await get("/unidades"))[0].id as string;
  const produto = async (nome: string) => (await post("/produtos", { nome, unidade_id: unidade, custo: "10,00", despesas_acessorias: "0", lojas: [{ loja_id: loja, minimo: "0", maximo: "100", atual: "0" }] })).id as string;
  const nomeFuradeira = `Furadeira Esc ${sufixo}`;
  const nomeParafusadeira = `Parafusadeira Esc ${sufixo}`;
  const nomeUm = `Cliente Espera Um ${sufixo}`;
  const nomeDois = `Cliente Espera Dois ${sufixo}`;
  const furadeira = await produto(nomeFuradeira);
  const parafusadeira = await produto(nomeParafusadeira);
  const clienteUm = (await post("/clientes", { tipo_pessoa: "PF", nome: nomeUm })).id as string;
  const clienteDois = (await post("/clientes", { tipo_pessoa: "PF", nome: nomeDois })).id as string;
  // duas esperas: a de um cliente por uma furadeira e a do outro pela parafusadeira (os filtros têm o que esconder)
  await post("/lista-espera", { cliente_id: clienteUm, item_id: furadeira, quantidade: "2" });
  await post("/lista-espera", { cliente_id: clienteDois, item_id: parafusadeira, quantidade: "1" });

  await entrar(page, email, { exato: true, aguardarSaida: true });

  // ---- «Avisar quando chegar» (ficha do produto): «Trocar» devolve a busca do cliente ----
  await page.goto(`/itens/produtos/${furadeira}`);
  // CEL-09A: na ficha do celular a espera fica em «Mais ações»
  if (await ehCelular(page)) {
    await botaoMaisDaLista(page).click();
    await itemDoMais(page, "Avisar na chegada do produto").click();
  } else await page.getByTestId("ficha-espera").click();
  const espera = page.getByRole("dialog", { name: "Avisar na chegada do produto" });
  await expect(espera).toBeVisible();
  await campoBusca(page, toque, "Cliente", espera).click();
  await caixaBusca(page, toque, "Cliente", espera).fill(nomeUm.slice(0, 18));
  await page.getByRole("option", { name: nomeUm }).first().click();
  await expect(espera.getByTestId("espera-cliente")).toHaveValue(nomeUm);
  await desfazCampo(page, toque, { campo: "Cliente", rotulo: "Alterar", nome: nomeUm, dentro: espera });
  await expect(espera.getByTestId("espera-cliente")).toHaveCount(0);
  // a busca volta a funcionar: o outro cliente entra no lugar
  await campoBusca(page, toque, "Cliente", espera).click();
  await caixaBusca(page, toque, "Cliente", espera).fill(nomeDois.slice(0, 19));
  await page.getByRole("option", { name: nomeDois }).first().click();
  await expect(espera.getByTestId("espera-cliente")).toHaveValue(nomeDois);

  // ---- Lista de espera: «Limpar produto» e «Limpar cliente» devolvem a busca e a lista inteira ----
  await page.goto("/estoque/lista-espera");
  const linhas = page.getByTestId("espera-linha");
  await expect(linhas).toHaveCount(2);
  // CEL-12: no celular os filtros de produto e cliente ficam na folha de filtros
  if (await ehCelular(page)) await page.getByRole("button", { name: "Filtrar lista de espera", exact: true }).click();
  await escolherOpcaoToque(page, toque, "Produto", "Furadeira", nomeFuradeira);
  await expect(linhas).toHaveCount(1);
  await expect(linhas).toContainText(nomeUm);
  await desfazCampo(page, toque, { campo: "Produto", rotulo: "Limpar produto", nome: nomeFuradeira });
  await expect(linhas).toHaveCount(2);
  await escolherOpcaoToque(page, toque, "Cliente", nomeDois.slice(0, 19), nomeDois);
  await expect(linhas).toHaveCount(1);
  await expect(linhas).toContainText(nomeParafusadeira);
  await desfazCampo(page, toque, { campo: "Cliente", rotulo: "Limpar cliente", nome: nomeDois });
  await expect(linhas).toHaveCount(2);

  // ---- Item alternativo (ficha do produto): «Trocar» devolve a busca e a troca vale ----
  await page.goto(`/itens/produtos/${furadeira}/editar`);
  await abrirParteDoItem(page, "Detalhes"); // CEL-09B: no celular o cadastro é em partes
  await page.locator("#s-alt").scrollIntoViewIfNeeded();
  await page.getByTestId("alt-adicionar").click();
  const alternativo = page.getByRole("dialog", { name: "Novo alternativo" });
  await expect(alternativo).toBeVisible();
  const buscaAlternativo = "Buscar item substituto";
  await campoBusca(page, toque, buscaAlternativo, alternativo).click();
  await caixaBusca(page, toque, buscaAlternativo, alternativo).fill("Parafusadeira");
  await page.getByRole("option", { name: nomeParafusadeira }).first().click();
  await expect(alternativo.getByRole("textbox", { name: "Item alternativo selecionado", exact: true })).toHaveValue(nomeParafusadeira);
  await desfazCampo(page, toque, { campo: "Item alternativo selecionado", busca: buscaAlternativo, rotulo: "Alterar", nome: nomeParafusadeira, dentro: alternativo });
  await campoBusca(page, toque, buscaAlternativo, alternativo).click();
  await caixaBusca(page, toque, buscaAlternativo, alternativo).fill("Parafusadeira");
  await page.getByRole("option", { name: nomeParafusadeira }).first().click();
  await expect(alternativo.getByRole("textbox", { name: "Item alternativo selecionado", exact: true })).toHaveValue(nomeParafusadeira);
});
