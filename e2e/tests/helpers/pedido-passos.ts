// Pedido em passos (LX-20): Cliente → Produtos → Pagamento → Salvar. Ajudantes do E2E para andar pelos passos.
import { expect, type Page } from "@playwright/test";
import { passoDoAssistente } from "./campos";
import { ehCelular } from "./navegacao";

/** «Continuar» do passo atual (a barra de baixo). */
export async function continuar(page: Page) {
  await page.getByTestId("passo-continuar").click();
}

/** Vai ao passo 1 a 4 pela trilha (livre quando os passos de antes estão completos, ou ao editar). */
export async function irAoPasso(page: Page, n: 1 | 2 | 3 | 4) {
  await page.getByTestId(`passo-${n}`).click();
  await expect(page.getByTestId(`passo-${n}`)).toHaveAttribute("aria-current", "step");
}

/** No passo 3: confirma o pagamento de propósito (a condição sugerida não vale sozinha). */
export async function confirmarPagamento(page: Page) {
  await page.getByTestId("confirmar-pagamento").click();
  await expect(page.getByTestId("pagamento-confirmado")).toBeVisible();
}

/** Abre «Dados da venda» (recolhido no celular e no tablet) para chegar aos campos de cabeçalho. */
export async function abrirDados(page: Page) {
  const d = page.locator("details.mais-dados");
  if (!(await d.evaluate((el) => (el as HTMLDetailsElement).open))) await d.locator("summary").click();
}

/** Do passo em que está até o passo 4: confirma o pagamento no passo 3 (se ainda não) e continua. Exige o que cada passo pede (cliente e itens). */
export async function ateRevisar(page: Page) {
  for (let i = 0; i < 4; i++) {
    if (await page.getByTestId("salvar-pedido").isVisible()) return;
    if (await page.getByTestId("confirmar-pagamento").isVisible()) await confirmarPagamento(page);
    await continuar(page);
  }
  await expect(page.getByTestId("salvar-pedido")).toBeVisible();
}

/** Passo 1: escolhe o cliente na busca (caixa no computador, folha no toque) e espera o cartão do cliente. */
export async function escolherCliente(page: Page, termo: string, opcao: string | RegExp = termo) {
  await page.getByLabel("Cliente", { exact: true }).last().waitFor();
  const abrir = page.getByRole("button", { name: "Cliente", exact: true });
  if (await abrir.count()) {
    await abrir.click();
    await page.getByRole("dialog", { name: "Cliente", exact: true }).getByRole("textbox").fill(termo);
  } else {
    const campo = page.getByRole("textbox", { name: "Cliente", exact: true });
    await campo.click();
    await campo.fill(termo);
  }
  await page.getByRole("option", { name: opcao }).click();
  await expect(page.getByTestId("cliente-escolhido")).toBeVisible();
}

/** Folha «Para quem é o pedido?» (escolha do cliente no Modo vendedor). */
export const folhaCliente = (p: Page) => p.getByRole("dialog", { name: "Cliente do pedido" });

/** Escolhe o cliente do pedido na tela «Pedido» do Modo vendedor. */
export async function escolherClienteDoCampo(p: Page, nome: string) {
  if (noCelular(p)) {
    await p.goto("/campo/pedido?passo=cliente");
    await escolherClienteCelular(p, nome);
    return;
  }
  await p.getByTestId("campo-cliente-card").click();
  await folhaCliente(p).getByPlaceholder("Nome, CNPJ ou telefone").fill(nome);
  await folhaCliente(p).getByRole("option", { name: new RegExp(nome) }).click();
  await p.getByTestId("campo-cliente-usar").click();
  await expect(folhaCliente(p)).toHaveCount(0);
}

/** Folha «Como e quando vai pagar?» (pagamento no Modo vendedor). */
export const folhaPag = (p: Page) => p.getByRole("dialog", { name: "Forma e prazo de pagamento" });

/** Linha do catálogo do Modo vendedor, filtrada pelo nome do produto. */
export const linhaCat = (p: Page, nome: string) => p.getByTestId("campo-produto").filter({ hasText: nome });

/** Cartão do rascunho na lista de rascunhos do Modo vendedor, filtrado pelo nome do cliente. */
export const cartaoRascunho = (p: Page, cliente: string) => p.getByTestId("campo-rascunho").filter({ hasText: cliente });

/** Botão único do passo atual do pedido no Modo vendedor («Etapa 4 de 4: revisar o pedido» etc.). */
export const ctaDoPasso = (p: Page) => p.getByTestId("campo-passo-cta");

/** Largura de celular: o pedido do vendedor é o fluxo em etapas do CEL-05; no tablet e no computador, o de folhas. */
export const noCelular = (p: Page) => (p.viewportSize()?.width ?? 1280) < 768;

/** No celular, etapa «Cliente do pedido»: busca e toca no cliente (o em atraso pede «Usar este cliente»). */
export async function escolherClienteCelular(p: Page, nome: string) {
  await p.getByRole("textbox", { name: "Buscar cliente por nome, CNPJ ou telefone" }).fill(nome);
  await p.getByTestId("campo-cliente-linha").filter({ hasText: nome }).first().click();
  const usar = p.getByTestId("campo-cliente-usar");
  const pagamento = p.getByRole("heading", { name: "Condições de pagamento" });
  await expect(usar.or(pagamento)).toBeVisible();
  if (await usar.isVisible()) await usar.click();
  await expect(pagamento).toBeVisible();
}

/** No celular, etapa «Condições de pagamento»: a primeira forma (a que a folha trazia marcada), à vista. */
export async function pagarAVistaCelular(p: Page) {
  const forma = p.getByTestId("campo-pag-formas").getByRole("radio").first();
  await forma.click();
  await expect(forma).toHaveAttribute("aria-checked", "true");
  if ((await forma.getAttribute("data-testid")) === "campo-pag-forma-boleto") await p.getByRole("radio", { name: "À vista" }).click();
}

/** No celular, o botão do rodapé da etapa de pagamento. */
export async function revisarCelular(p: Page) {
  await p.getByRole("button", { name: "Revisar pedido" }).click();
  await expect(p).toHaveURL(/\/campo\/revisar$/);
}

/** O rodapé da tarefa do pedido no celular (total e a ação do momento). */
export const rodapeDoPedido = (p: Page) => p.getByTestId("rodape-tarefa");

/** O botão de enviar da revisão: no celular, a ação do rodapé; no tablet e no computador, «Enviar ao sistema». */
export const botaoEnviar = (p: Page) => (noCelular(p) ? rodapeDoPedido(p).getByRole("button", { name: /^(Enviar pedido|Registrar venda)$/ }) : p.getByTestId("campo-enviar"));

/**
 * Envia pela revisão e chega à lista, onde está o cartão do envio. No celular há antes a tela «Pedido enviado» (CEL-05);
 * «Ver pedidos» leva à lista.
 */
export async function enviarDaRevisao(p: Page) {
  await botaoEnviar(p).click();
  if (!noCelular(p)) return;
  await p.getByTestId("campo-enviado-pedidos").click();
  await expect(p).toHaveURL(/\/campo\/rascunhos$/);
}

/** «Mais ações» da revisão no celular. */
async function acaoDaRevisao(p: Page, nome: string | RegExp) {
  await p.getByTestId("campo-mais-acoes").click();
  await p.getByRole("dialog").getByRole("button", { name: nome }).click();
}

/** «Salvar rascunho» da revisão. */
export async function salvarDaRevisao(p: Page) {
  if (noCelular(p)) await acaoDaRevisao(p, "Salvar rascunho");
  else await p.getByTestId("campo-salvar").click();
}

/** «Assinar e salvar» (ou «Assinar novamente») da revisão. */
export async function assinarDaRevisao(p: Page) {
  if (noCelular(p)) await acaoDaRevisao(p, /^Assinar/);
  else await p.getByTestId("campo-assinar").click();
}

/** O rótulo da ação de assinar: no celular ela mora em «Mais ações», que é fechada depois de conferir. */
export async function conferirRotuloDeAssinar(p: Page, rotulo: string) {
  if (!noCelular(p)) {
    await expect(p.getByTestId("campo-assinar")).toHaveText(rotulo);
    return;
  }
  await p.getByTestId("campo-mais-acoes").click();
  const folha = p.getByRole("dialog", { name: "Mais ações" });
  await expect(folha.getByRole("button", { name: /^Assinar/ })).toHaveText(rotulo);
  await folha.getByRole("button", { name: "Fechar", exact: true }).click(); // a alça da folha é «Arrastar para fechar»
  await expect(folha).toHaveCount(0);
}

/** Onde os itens do pedido são editados: no celular, a folha do carrinho; no tablet e no computador, a própria tela do pedido. */
export async function abrirItensDoPedido(p: Page) {
  await p.goto("/campo/pedido");
  if (!noCelular(p)) return p.locator("body");
  await p.getByRole("button", { name: /^Itens do pedido/ }).first().click();
  const folha = p.getByRole("dialog", { name: "Itens do pedido" });
  await expect(folha).toBeVisible();
  return folha;
}

/** O total do pedido em andamento, na tela em que se está. */
export const totalDoPedido = (p: Page) => (noCelular(p) ? rodapeDoPedido(p).locator("strong") : p.getByTestId("campo-barra-total"));

/** Onde a tela do pedido mostra o cliente escolhido. */
export const clienteDoPedido = (p: Page) => (noCelular(p) ? p.locator(".cc-pagamento [data-testid=campo-cliente-ficha], .cc-itens .cp-sub") : p.getByTestId("campo-cliente-card"));

/** Navega sem recarregar: nas telas do pedido no celular não há barra de baixo para tocar. */
export const irDentroDoApp = (p: Page, caminho: string) =>
  p.evaluate((para) => {
    history.pushState({}, "", para);
    dispatchEvent(new PopStateEvent("popstate"));
  }, caminho);

/** Leva o pedido em andamento à revisão: cliente (quando pedido), pagamento à vista e «Revisar pedido». Só no celular. */
export async function concluirCelular(p: Page, cliente?: string) {
  await p.goto(cliente ? "/campo/pedido?passo=cliente" : "/campo/pedido");
  if (cliente) await escolherClienteCelular(p, cliente);
  await pagarAVistaCelular(p);
  await revisarCelular(p);
}

/** O vendedor nunca vê custo nem margem: confere o texto da tela inteira. */
export const semCusto = async (p: Page) => expect(await p.locator("body").innerText()).not.toMatch(/Margem|custo/i);

/** Soma 1 un do produto no catálogo do Modo vendedor (o «+» rápido). */
export async function adicionarAoPedido(p: Page, nome: string) {
  await p.goto("/campo");
  await p.getByRole("searchbox", { name: "Buscar produto" }).fill(nome);
  await linhaCat(p, nome).getByRole("button", { name: `Adicionar ${nome}` }).click();
  // o «+» vira o contador da linha quando o pedido registra a unidade; sem esperar, um goto logo depois (montarPedido) abria o pedido vazio no toque
  await expect(p.getByRole("group", { name: `Quantidade de ${nome}` }).first()).toBeVisible();
  if (noCelular(p)) await expect(p.getByTestId("campo-topo-pedido")).not.toHaveAccessibleName("Itens do pedido: 0");
  else await expect(p.getByRole("link", { name: "Pedido em andamento" })).not.toContainText("Novo pedido");
}

/**
 * Espera o pedido em andamento ter `linhas` linhas no aparelho (IndexedDB). A tela já mostra a mudança, mas a gravação é assíncrona:
 * um goto logo depois (ex.: remover uma linha e abrir o catálogo) recarrega a página antes dela e o pedido volta como estava.
 */
export async function esperarPedidoGuardado(p: Page, linhas: number) {
  await expect.poll(async () => (await linhasGuardadas(p)).length).toBe(linhas);
}

/** O mesmo para as quantidades: espera o aparelho guardar as linhas com estas quantidades, na ordem. */
export async function esperarQuantidadesGuardadas(p: Page, quantidades: number[]) {
  await expect.poll(async () => (await linhasGuardadas(p)).map((l) => Number(l.quantidade))).toEqual(quantidades);
}

/** As linhas do pedido em andamento, como estão no aparelho. */
function linhasGuardadas(p: Page) {
  return p.evaluate(async () => {
    const db = await new Promise<IDBDatabase>((ok, erro) => {
      const q = indexedDB.open("nitrous-campo");
      q.onsuccess = () => ok(q.result);
      q.onerror = () => erro(q.error);
    });
    const chaves = await new Promise<IDBValidKey[]>((ok) => { const q = db.transaction("rascunhos").objectStore("rascunhos").getAllKeys(); q.onsuccess = () => ok(q.result); });
    const todos = await new Promise<{ linhas?: { quantidade: string }[] }[]>((ok) => { const q = db.transaction("rascunhos").objectStore("rascunhos").getAll(); q.onsuccess = () => ok(q.result); });
    db.close();
    // o pedido em andamento tem a chave «usuário:loja»; os rascunhos guardados (VC-06) começam por «rasc:»
    const atual = todos.find((_, i) => !String(chaves[i]).startsWith("rasc:"));
    return atual?.linhas ?? [];
  });
}

/** Monta um pedido completo no Modo vendedor (cliente, produto e pagamento confirmado) e abre a revisão. */
export async function montarPedido(p: Page, cliente: string, produto: string) {
  await adicionarAoPedido(p, produto);
  if (noCelular(p)) {
    await p.goto("/campo/pedido?passo=cliente");
    await escolherClienteCelular(p, cliente);
    await pagarAVistaCelular(p);
    await revisarCelular(p);
    return;
  }
  await p.goto("/campo/pedido");
  await p.getByTestId("campo-cliente-card").click();
  await folhaCliente(p).getByRole("option", { name: new RegExp(cliente) }).click();
  await p.getByTestId("campo-cliente-usar").click();
  await p.getByTestId("campo-pagamento-card").click();
  await folhaPag(p).getByTestId("campo-pag-confirmar").click();
  await expect(ctaDoPasso(p)).toHaveText("Etapa 4 de 4: revisar o pedido");
  await ctaDoPasso(p).click();
  await expect(p).toHaveURL(/\/campo\/revisar$/);
}

/** O que está guardado no IndexedDB do campo (leitura direta: o build de produção não expõe os módulos). */
export const guardado = (page: Page, loja: string) =>
  page.evaluate(
    (nome) =>
      new Promise<unknown[]>((ok) => {
        const o = indexedDB.open("nitrous-campo");
        o.onerror = () => ok([]);
        o.onsuccess = () => {
          const db = o.result;
          if (!db.objectStoreNames.contains(nome)) return ok([]);
          const c = db.transaction(nome).objectStore(nome).getAll();
          c.onsuccess = () => (db.close(), ok(c.result));
          c.onerror = () => ok([]);
        };
      }),
    loja,
  );

/** Cliente já guardado no aparelho (escolhido na lista, sem sinal). */
export async function clienteDoCache(p: Page, nome: string) {
  if (noCelular(p)) {
    await p.goto("/campo/pedido?passo=cliente");
    await expect(p.getByTestId("campo-cliente-offline")).toBeVisible();
    await escolherClienteCelular(p, nome);
    return;
  }
  await p.goto("/campo/pedido");
  await p.getByTestId("campo-cliente-card").click();
  await expect(p.getByTestId("campo-cliente-offline")).toBeVisible();
  await folhaCliente(p).getByPlaceholder("Nome, CNPJ ou telefone").fill(nome);
  await folhaCliente(p).getByRole("option", { name: new RegExp(nome) }).click();
  await p.getByTestId("campo-cliente-usar").click();
}

/** Pagamento à vista na forma que já vem marcada, e abre a revisão. */
export async function pagarERevisar(p: Page, cliente: string) {
  if (noCelular(p)) {
    // vindo do catálogo ou da folha dos itens, falta abrir a etapa do pagamento
    const folha = p.getByRole("dialog", { name: "Itens do pedido" });
    if ((await folha.isVisible()) || !(await p.getByRole("heading", { name: "Condições de pagamento" }).isVisible())) await p.goto("/campo/pedido");
    await pagarAVistaCelular(p);
    await revisarCelular(p);
    await expect(p.getByTestId("campo-frase")).toContainText(`${cliente} vai pagar`);
    return;
  }
  await p.getByTestId("campo-pagamento-card").click();
  await folhaPag(p).getByTestId("campo-pag-confirmar").click();
  await expect(p.getByTestId("campo-passo-cta")).toHaveText("Etapa 4 de 4: revisar o pedido");
  await p.getByTestId("campo-passo-cta").click();
  await expect(p).toHaveURL(/\/campo\/revisar$/);
  await expect(p.getByTestId("campo-frase")).toContainText(`${cliente} vai pagar`);
}

/** Cliente novo cadastrado sem sinal, pelo passo a passo do E-01. */
export async function clienteNovo(p: Page, nome: string, cpf: string) {
  if (noCelular(p)) await p.goto("/campo/pedido?passo=cliente");
  else {
    await p.goto("/campo/pedido");
    await p.getByTestId("campo-cliente-card").click();
  }
  await p.getByTestId("campo-cliente-novo").click();
  const doc = p.getByTestId("etapa-documento");
  await doc.fill(cpf);
  await expect(p.getByTestId("etapa-documento-status")).toHaveText("CPF válido.");
  await doc.press("Enter");
  await expect(passoDoAssistente(p)).toHaveText(/^Etapa 2 de [0-9]+: Dados$/);
  await p.getByTestId("nome").fill(nome);
  for (let i = 0; i < 7 && !(await p.getByTestId("revisao").isVisible()); i++) await p.getByTestId("assistente-proximo").click();
  await expect(p.getByTestId("revisao")).toContainText(nome);
  await p.getByTestId("salvar").click();
  await expect(noCelular(p) ? p.locator(".cc-pagamento [data-testid=campo-cliente-ficha]") : p.getByTestId("campo-cliente-card")).toContainText(nome);
  await expect(p.locator(".asst")).toHaveCount(0);
}

// CEL-06b (desenho `pedidos`): no celular as duas listas dos Pedidos estão na mesma tela; no computador e no tablet são abas.
export async function abrirAbaDosPedidos(page: Page, aba: "Rascunhos" | "No sistema") {
  if (!(await ehCelular(page))) await page.getByRole("tab", { name: new RegExp(aba) }).click();
}

/** Quantos pedidos com envio pendente a tela anuncia: a aba «Rascunhos» ou, no celular, a pílula «Envio pendente». */
export async function esperarContagemDeRascunhos(page: Page, n: number) {
  const onde = (await ehCelular(page)) ? page.getByTestId("campo-quais-pendentes") : page.getByRole("tab", { name: /Rascunhos/ });
  await expect(onde).toContainText(String(n));
}
