import { expect, test, type Page } from "@playwright/test";
import { passoDoAssistente } from "./helpers/campos";
import { adicionarAoPedido, clienteDoPedido, escolherClienteCelular, esperarQuantidadesGuardadas, folhaCliente as folha, noCelular as telaEstreita, rodapeDoPedido } from "./helpers/pedido-passos";
import { LIMITE_INFERIOR_TOQUE, medirLayout, aplicarTema } from "./helpers/layout";
import { perfil } from "./helpers/perfil";
import { cadastrarEmpresa, emailUnico, apiLogada } from "./helpers/empresa";
import { hoje as hojeBR } from "./datas";
import { TEMPO } from "./helpers/tempos";
import { abrirPedidoDoCampo, ehCelular } from "./helpers/navegacao";

// VC-05: escolher o cliente do pedido em campo, agora dentro do pedido por passos (/campo/pedido, VC-04): provar que escolher
// e cadastrar cliente não perde o carrinho. No celular (CEL-05) a escolha é a primeira etapa do pedido, com um toque por cliente.


/** Sem rolagem lateral, alvos ≥ 44 px e campos ≥ 16 px (no toque) dentro da folha, no tema atual. */
async function confereLayout(p: Page, toque: boolean) {
  const geral = await medirLayout(p, { navegacao: ".sheet, .modal", minimo: toque ? 44 : 0 });
  expect(geral, geral.join(" | ")).toEqual([]);
  if (!toque) return;
  const ruins = await p.evaluate((limite) => {
    const out: string[] = [];
    for (const el of document.querySelectorAll<HTMLElement>(".sheet input, .sheet button")) {
      const b = el.getBoundingClientRect();
      if (!b.width || !b.height) continue;
      if (el.tagName === "INPUT" && parseFloat(getComputedStyle(el).fontSize) < 16) out.push(`fonte < 16px: ${el.getAttribute("aria-label")}`);
      if (b.height <= limite && !el.classList.contains("sheet-grab")) out.push(`alvo ${Math.round(b.height)}px: ${el.textContent?.trim().slice(0, 30)}`);
    }
    return out;
  }, LIMITE_INFERIOR_TOQUE);
  expect(ruins, ruins.join("\n")).toEqual([]);
}

test("escolher cliente em campo: busca, carteira, crédito antes, pedido hoje e cadastro rápido sem perder o carrinho", async ({ page }, info) => {
  test.setTimeout(TEMPO.fluxoLongo);
  const toque = perfil(info).toque;
  const email = emailUnico("vc05", info);
  await cadastrarEmpresa(page, "Campo VC05", email, { nome: "Admin VC05" });

  const { cabecalho: headers, post } = await apiLogada(page.request, email);
  const me = await (await page.request.get("/v1/auth/me", { headers })).json();
  // um cliente na carteira do vendedor (com limite de crédito e telefone) e outro fora dela
  const bom = await post("/clientes", { tipo_pessoa: "PF", nome: "Bom Preco Campo", documento: "52998224725", celular: "11999991234", vendedor_id: me.funcionario_id, limite_credito: "1000.00" });
  await post("/clientes", { tipo_pessoa: "PF", nome: "Padaria Sol Campo", documento: "12345678909" });
  const produto = await post("/produtos", { nome: "Produto VC05", custo: "4", valor_venda: "10", lojas: [{ loja_id: me.loja_atual.id, atual: "20" }] });
  const hoje = hojeBR();
  await post("/orcamentos", { cliente_id: bom.id, data: hoje, itens: [{ item_id: produto.id, quantidade: "2" }] });

  if (telaEstreita(page)) return escolherNoCelular(page, toque, headers);

  // monta o carrinho de verdade no catálogo (1 produto, 2 un) e segue ao pedido
  await page.goto("/campo");
  await page.getByRole("searchbox", { name: "Buscar produto" }).fill("Produto VC05");
  const linha = page.getByTestId("campo-produto").filter({ hasText: "Produto VC05" });
  await linha.getByRole("button", { name: "Adicionar Produto VC05" }).click();
  await linha.getByRole("button", { name: "Mais Produto VC05" }).click();
  await expect(page.getByTestId("campo-barra-itens")).toHaveText("1 item · 2 un");
  await abrirPedidoDoCampo(page);
  await expect(page).toHaveURL(/\/campo\/pedido$/);
  await page.getByRole("button", { name: "Mais Produto VC05" }).click();
  // no celular a faixa do pedido não se repete na tela do pedido (CEL-01): quem diz o que há no carrinho é o título «Produtos»
  const noCelular = await ehCelular(page);
  const carrinho = noCelular ? page.getByRole("heading", { name: /^Produtos ·/ }) : page.getByTestId("campo-barra-itens");
  const comTresUnidades = noCelular ? "Produtos · 1 item · 3 un" : "1 item · 3 un";
  await expect(carrinho).toHaveText(comTresUnidades);
  const cartao = page.getByTestId("campo-cliente-card");
  await expect(cartao).toContainText("Toque para selecionar");
  await cartao.click();
  await expect(folha(page)).toBeVisible();

  // a carteira vem primeiro; «Todos» a um toque
  await expect(folha(page).getByRole("button", { name: /^Minha carteira · 1$/ })).toBeVisible();
  await expect(folha(page).getByRole("button", { name: /^Todos · 2$/ })).toBeVisible();
  const opcao = (nome: RegExp) => folha(page).getByRole("option", { name: nome });
  await expect(opcao(/Bom Preco Campo/)).toBeVisible();
  await expect(opcao(/Padaria Sol Campo/)).toHaveCount(0);
  // «pedido hoje» aparece na linha, antes de escolher
  await expect(opcao(/Bom Preco Campo/)).toContainText("1 pedido hoje");

  for (const tema of ["light", "dark"]) {
    await aplicarTema(page, tema);
    await confereLayout(page, toque);
  }
  await aplicarTema(page, "light");

  await folha(page).getByRole("button", { name: /^Todos · 2$/ }).click();
  await expect(opcao(/Padaria Sol Campo/)).toBeVisible();
  await expect(opcao(/Bom Preco Campo/)).toBeVisible();

  // busca por telefone (com máscara), por CPF e por nome
  const busca = folha(page).getByRole("textbox", { name: "Buscar cliente por nome, CNPJ ou telefone" });
  await busca.fill("(11) 99999-1234");
  await expect(opcao(/Bom Preco Campo/)).toBeVisible();
  await expect(opcao(/Padaria Sol Campo/)).toHaveCount(0);
  await busca.fill("123.456.789-09");
  await expect(opcao(/Padaria Sol Campo/)).toBeVisible();
  await expect(opcao(/Bom Preco Campo/)).toHaveCount(0);
  await busca.fill("bom preco");
  await expect(opcao(/Bom Preco Campo/)).toBeVisible();
  await expect(opcao(/Padaria Sol Campo/)).toHaveCount(0);

  // o crédito aparece ANTES de confirmar
  await opcao(/Bom Preco Campo/).click();
  const ficha = page.getByTestId("campo-cliente-ficha");
  await expect(ficha).toContainText("Bom Preco Campo");
  await expect(ficha).toContainText(/Limite R\$\s*1\.000,00 · em uso R\$\s*0,00 · disponível R\$\s*1\.000,00/);
  await expect(ficha).toContainText("1 pedido hoje");
  await expect(cartao).toContainText("Toque para selecionar"); // só escolhe ao confirmar
  await confereLayout(page, toque);
  await page.getByTestId("campo-cliente-usar").click();
  await expect(folha(page)).toHaveCount(0);
  await expect(cartao).toContainText("Bom Preco Campo");
  await expect(carrinho).toHaveText(comTresUnidades);

  // recentes no topo, sem digitar
  await cartao.click();
  await expect(folha(page).getByRole("region", { name: "Recentes" }).getByRole("button", { name: /Bom Preco Campo/ })).toBeVisible();
  await expect(opcao(/Bom Preco Campo/)).toHaveAttribute("aria-selected", "true");

  // cadastro rápido pelo passo a passo do E-01; volta ao pedido com o cliente novo e o carrinho intacto
  const url = page.url();
  await page.getByTestId("campo-cliente-novo").click();
  const doc = page.getByTestId("etapa-documento");
  await doc.fill("11144477735");
  await expect(page.getByTestId("etapa-documento-status")).toHaveText("CPF válido.");
  await doc.press("Enter");
  await expect(passoDoAssistente(page)).toHaveText(/^Etapa 2 de [0-9]+: Dados$/);
  await expect(page.getByRole("button", { name: "Ver formulário completo" })).toHaveCount(0);
  await page.getByTestId("nome").fill("Cliente Novo Campo");
  for (let i = 0; i < 7 && !(await page.getByTestId("revisao").isVisible()); i++) await page.getByTestId("assistente-proximo").click();
  await expect(page.getByTestId("revisao")).toContainText("Cliente Novo Campo");
  await page.getByTestId("salvar").click();
  await expect(cartao).toContainText("Cliente Novo Campo");
  await expect(carrinho).toHaveText(comTresUnidades);
  expect(page.url()).toBe(url);
  await expect(page.locator(".asst")).toHaveCount(0);

  // o cliente novo existe de verdade e já é o primeiro dos recentes
  const lista = await (await page.request.get("/v1/clientes?q=Cliente%20Novo%20Campo", { headers })).json();
  expect(lista.items).toHaveLength(1);
  await cartao.click();
  await expect(folha(page).getByRole("region", { name: "Recentes" }).getByRole("button").first()).toContainText("Cliente Novo Campo");
});

/** O mesmo roteiro na etapa «Cliente do pedido» do celular (CEL-05): um toque escolhe e o crédito aparece na etapa seguinte. */
async function escolherNoCelular(page: Page, toque: boolean, headers: Record<string, string>) {
  const confere = async () => {
    // o índice de letras é um controle só, de arrastar: as letras não são alvos separados (como no teste dos moldes)
    const geral = await medirLayout(page, { navegacao: ".cel-topo, .cc-cliente button, .cc-cliente input, .cel-rodape", minimo: toque ? 44 : 0 });
    expect(geral, geral.join(" | ")).toEqual([]);
  };
  const linhas = (nome: RegExp) => page.getByTestId("campo-cliente-linha").filter({ hasText: nome });
  const recentes = page.getByRole("region", { name: "Recentes" }).getByRole("button");
  const voltarAoCliente = async () => {
    await page.getByRole("button", { name: "Voltar", exact: true }).click();
    await expect(page.getByRole("heading", { name: "Cliente do pedido", level: 1 })).toBeVisible();
  };

  await page.goto("/campo");
  await page.getByRole("searchbox", { name: "Buscar produto" }).fill("Produto VC05");
  const linha = page.getByTestId("campo-produto").filter({ hasText: "Produto VC05" });
  await linha.getByRole("button", { name: "Adicionar Produto VC05" }).click();
  await linha.getByRole("button", { name: "Mais Produto VC05" }).click();
  await expect(linha.getByTestId("campo-qtd")).toHaveText("2");
  await rodapeDoPedido(page).getByRole("button", { name: "Selecionar cliente" }).click();
  await expect(page).toHaveURL(/\/campo\/pedido$/);
  await page.getByRole("button", { name: /^Itens do pedido/ }).click();
  const itens = page.getByRole("dialog", { name: "Itens do pedido" });
  await itens.getByRole("button", { name: "Mais Produto VC05" }).click();
  await itens.getByRole("button", { name: "Fechar", exact: true }).click();
  await esperarQuantidadesGuardadas(page, [3]);
  await expect(rodapeDoPedido(page).getByRole("button", { name: "Selecione o cliente" })).toBeVisible();

  // a carteira vem primeiro; «Todos» a um toque; «pedido hoje» aparece na linha, antes de escolher
  await expect(page.getByRole("button", { name: /^Minha carteira · 1$/ })).toBeVisible();
  await expect(page.getByRole("button", { name: /^Todos · 2$/ })).toBeVisible();
  await expect(linhas(/Bom Preco Campo/)).toContainText("1 pedido hoje");
  await expect(linhas(/Padaria Sol Campo/)).toHaveCount(0);
  for (const tema of ["light", "dark"]) {
    await aplicarTema(page, tema);
    await confere();
  }
  await aplicarTema(page, "light");
  await page.getByRole("button", { name: /^Todos · 2$/ }).click();
  await expect(linhas(/Padaria Sol Campo/)).toBeVisible();
  await expect(linhas(/Bom Preco Campo/)).toBeVisible();

  // busca por telefone (com máscara), por CPF e por nome
  const busca = page.getByRole("textbox", { name: "Buscar cliente por nome, CNPJ ou telefone" });
  await busca.fill("(11) 99999-1234");
  await expect(linhas(/Bom Preco Campo/)).toBeVisible();
  await expect(linhas(/Padaria Sol Campo/)).toHaveCount(0);
  await busca.fill("123.456.789-09");
  await expect(linhas(/Padaria Sol Campo/)).toBeVisible();
  await expect(linhas(/Bom Preco Campo/)).toHaveCount(0);
  await busca.fill("bom preco");
  await expect(linhas(/Bom Preco Campo/)).toBeVisible();
  await expect(linhas(/Padaria Sol Campo/)).toHaveCount(0);

  // um toque escolhe e abre o pagamento, com o crédito à vista antes de qualquer envio
  await linhas(/Bom Preco Campo/).click();
  const ficha = page.getByTestId("campo-cliente-ficha");
  await expect(ficha).toContainText("Bom Preco Campo");
  await expect(ficha).toContainText(/Limite R\$\s*1\.000,00 · em uso R\$\s*0,00 · disponível R\$\s*1\.000,00/);
  await expect(ficha).toContainText("1 pedido hoje");
  await expect(clienteDoPedido(page)).toContainText("Bom Preco Campo");
  await esperarQuantidadesGuardadas(page, [3]);
  await confere();

  // recentes no topo, sem digitar, com o escolhido marcado
  await voltarAoCliente();
  await expect(recentes.filter({ hasText: "Bom Preco Campo" })).toHaveAttribute("aria-pressed", "true");

  // cadastro rápido pelo passo a passo do E-01; volta ao pedido com o cliente novo e o carrinho intacto
  const url = page.url();
  await page.getByTestId("campo-cliente-novo").click();
  const doc = page.getByTestId("etapa-documento");
  await doc.fill("11144477735");
  await expect(page.getByTestId("etapa-documento-status")).toHaveText("CPF válido.");
  await doc.press("Enter");
  await expect(passoDoAssistente(page)).toHaveText(/^Etapa 2 de [0-9]+: Dados$/);
  await expect(page.getByRole("button", { name: "Ver formulário completo" })).toHaveCount(0);
  await page.getByTestId("nome").fill("Cliente Novo Campo");
  for (let i = 0; i < 7 && !(await page.getByTestId("revisao").isVisible()); i++) await page.getByTestId("assistente-proximo").click();
  await expect(page.getByTestId("revisao")).toContainText("Cliente Novo Campo");
  await page.getByTestId("salvar").click();
  await expect(clienteDoPedido(page)).toContainText("Cliente Novo Campo");
  await esperarQuantidadesGuardadas(page, [3]);
  expect(page.url()).toBe(url);
  await expect(page.locator(".asst")).toHaveCount(0);

  // o cliente novo existe de verdade e já é o primeiro dos recentes
  const lista = await (await page.request.get("/v1/clientes?q=Cliente%20Novo%20Campo", { headers })).json();
  expect(lista.items).toHaveLength(1);
  await voltarAoCliente();
  await expect(recentes.first()).toContainText("Cliente Novo Campo");
}

// VALOR-78 (B1): quem não vê o crédito não é informado de que o cliente está sem limite.
test("escolher cliente em campo: crédito oculto não aparece como sem limite", async ({ page }, info) => {
  test.setTimeout(TEMPO.fluxoLongo);
  const email = emailUnico("valor78-oculto", info);
  await cadastrarEmpresa(page, "Campo Crédito Oculto", email, { nome: "Admin Oculto" });
  const { cabecalho, post } = await apiLogada(page.request, email);
  const me = await (await page.request.get("/v1/auth/me", { headers: cabecalho })).json();
  const cliente = (await post("/clientes", { tipo_pessoa: "PF", nome: "Mercearia Oculta Campo", documento: "52998224725", vendedor_id: me.funcionario_id, limite_credito: "1000.00" })).id as string;
  await post("/produtos", { nome: "Produto Oculto", custo: "4", valor_venda: "10", lojas: [{ loja_id: me.loja_atual.id, atual: "20" }] });
  // a ocultação é conferida no servidor (testes Go do PERM-17); aqui a tela recebe o cadastro como ele o manda a quem não vê o crédito
  await page.route(new RegExp(`/v1/clientes/${cliente}$`), async (rota) => {
    if (rota.request().method() !== "GET") return rota.fallback();
    const resposta = await rota.fetch();
    await rota.fulfill({ response: resposta, json: { ...(await resposta.json()), limite_credito: "", limite_em_uso: "", limite_comprometido: "", campos_ocultos: ["credito"], rede: { matriz_id: cliente, matriz_nome: "Matriz Oculta", empresas: 2, limite: "", em_uso: "", comprometido: "", limite_da_rede: false } } });
  });

  await adicionarAoPedido(page, "Produto Oculto");
  if (telaEstreita(page)) {
    await page.goto("/campo/pedido?passo=cliente");
    await escolherClienteCelular(page, "Mercearia Oculta Campo");
  } else {
    await page.goto("/campo/pedido");
    await page.getByTestId("campo-cliente-card").click();
    await folha(page).getByRole("option", { name: /Mercearia Oculta Campo/ }).click();
  }
  const ficha = page.getByTestId("campo-cliente-ficha");
  await expect.soft(ficha).toContainText("Oculto para o seu acesso");
  await expect.soft(ficha).not.toContainText("Sem limite");
  await expect.soft(ficha).not.toContainText("R$");

  // o aviso da rede, na ficha do cliente, também não afirma «sem limite» nem mostra valor zerado
  await page.goto(`/cadastros/clientes/${cliente}`);
  const aviso = page.getByTestId("rede-aviso");
  await expect.soft(aviso).toContainText("Oculto para o seu acesso");
  await expect.soft(aviso).not.toContainText("sem limite");
  await expect.soft(aviso).not.toContainText("R$");
});
