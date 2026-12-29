import { empresaPorApi } from "./helpers/api-empresa";
import { expect, test, type Locator } from "@playwright/test";
import { usaFakesDosCanais } from "./helpers/fake-exclusivo";
import { falharLista } from "./helpers/falhar-rota";
import { conferirAlturaDeToque, verificaLayout } from "./helpers/layout";
import { perfil } from "./helpers/perfil";
import { assentar, recarregarAte } from "./helpers/esperas";
import { fotografar } from "./helpers/capturas";
import { contarRequisicoes, semNovaRequisicao } from "./helpers/requisicoes";
import { entrar } from "./helpers/empresa";
import { API_BASE as api } from "./helpers/ambiente";
import { TEMPO } from "./helpers/tempos";

// CV-09: caixa de perguntas e mensagens pós-venda dos canais. Fluxo inteiro contra o Mercado Livre FALSO (api/cmd/mlfake; nunca o
// real): o aviso do canal vira pergunta, o sino avisa, o vendedor responde com uma resposta rápida, o aviso de contato bloqueia o
// envio, a conversa pós-venda é respondida. Computador e perfis de toque (no celular, lista e conversa são telas separadas).
// UX-27: no fim, com a API em 500, a conversa, as respostas rápidas e as tabelas de preço das configurações da conta mostram o
// erro com «Tentar de novo», nunca a conversa vazia, «Nenhuma resposta rápida ainda» nem o campo sem opções.
// Roda com --workers=1: o Mercado Livre falso é um só e guarda o estado do cenário.

const ml = process.env.E2E_ML_URL ?? "";

test.skip(!ml, "sem E2E_ML_URL (Mercado Livre falso): suba a pilha pela scripts/ci-local.sh");
usaFakesDosCanais(); // um spec de canais por vez: os falsos têm estado único

test("perguntas e mensagens: aviso vira pergunta, sino, resposta rápida, bloqueio de contato e conversa pós-venda", async ({ page, request, hasTouch }, info) => {
  test.setTimeout(TEMPO.outro(420_000));
  const { celular, toque } = perfil(info);
  const run = `${Date.now().toString(36)}${info.project.name.replace(/[^a-z0-9]/g, "")}`;
  const vendedor = `8${String(Date.now()).slice(-8)}`;
  const anuncioId = `MLB${vendedor}1`;
  const pacote = `31${String(Date.now()).slice(-8)}`;

  // ---- preparo: empresa, Mercado Livre falso com um anúncio e duas perguntas ----
  const { email } = await empresaPorApi(request, { prefixo: "perguntas", empresa: "Perguntas E2E", nome: "Dono Perguntas", base: api }, info);
  await request.post(`${ml}/__fake/reset`);
  await request.post(`${ml}/__fake/vendedor`, { data: { id: vendedor, tipo: "PJ" } });
  await request.post(`${ml}/__fake/anuncios`, { data: [{ ExtID: anuncioId, Titulo: "Camiseta Perguntas Tamanho M", Permalink: `https://produto.mercadolivre.com.br/${anuncioId}`, SKU: `PG-${run}`.toUpperCase(), Estado: "ativo", Preco: "60.00", Qtd: 5 }] });

  await entrar(page, email, { exato: true, titulo: "Dono" });

  // conecta a conta pelo OAuth falso
  await page.goto("/canais");
  await page.getByTestId("conectar-conta").click();
  await page.getByRole("dialog", { name: "Conectar uma conta de canal" }).getByTestId("conectar-continuar").click();
  await expect(page.getByText("Conta conectada.").first()).toBeVisible({ timeout: 30_000 });

  const agora = Date.now();
  const criadas: { ExtID: string }[] = await (await request.post(`${ml}/__fake/perguntas`, {
    data: [
      { AnuncioExtID: anuncioId, Texto: "Tem no tamanho G? Qual o prazo de entrega?", CompradorExtID: "5550101", CriadaEm: new Date(agora - 2 * 3600_000).toISOString() },
      { AnuncioExtID: anuncioId, Texto: "Vocês emitem nota fiscal?", CompradorExtID: "5550202", CriadaEm: new Date(agora - 30 * 60_000).toISOString() },
    ],
  })).json();
  const avisar = (topic: string, recurso: string, id: string) =>
    request.post(`${api}/v1/canais/avisos/ml`, { data: { _id: id, topic, resource: recurso, user_id: Number(vendedor), application_id: 1234567890123456, attempts: 1 } });
  for (const q of criadas) expect((await avisar("questions", `/questions/${q.ExtID}`, `q-${q.ExtID}`)).ok()).toBeTruthy();

  // ---- a caixa: as duas perguntas chegam, a mais antiga primeiro; o selo da aba e o sino contam ----
  await page.goto("/canais/perguntas");
  await expect(page.getByRole("heading", { level: 1, name: "Perguntas e mensagens" })).toBeVisible();
  const itens = page.getByTestId("pergunta-item");
  await recarregarAte(page, () => expect(itens).toHaveCount(2, { timeout: 2000 }), { tentativas: 20 });
  await expect(itens).toHaveCount(2);
  await expect(itens.first()).toContainText("tamanho G");
  // o título do anúncio entra quando a importação dos anúncios termina (antes disso a linha mostra só o código)
  await recarregarAte(page, () => expect(itens.first()).toContainText("Camiseta Perguntas Tamanho M", { timeout: 2000 }));
  await expect(itens.first()).toContainText("Camiseta Perguntas Tamanho M");
  await expect(itens.first()).toContainText(/vence em/);
  if (celular) {
    await expect(page.getByTestId("perguntas-seg-perguntas")).toContainText("2");
    await page.goto("/");
    await recarregarAte(page, () => expect(page.getByTestId("sino-selo")).toBeVisible({ timeout: 2000 }), { tentativas: 20 });
    await expect(page.getByTestId("sino-selo")).toBeVisible();
    await page.goto("/canais/perguntas");
    await expect(itens).toHaveCount(2);
  } else {
    await expect(page.getByRole("tab", { name: /Perguntas e mensagens/ })).toContainText("2");
    await recarregarAte(page, () => expect(page.getByTestId("sino-selo")).toBeVisible({ timeout: 2000 }), { tentativas: 20 });
    await expect(page.getByTestId("sino-selo")).toBeVisible();
  }
  if (hasTouch) await verificaLayout(page, { formularios: true });
  await fotografar(page, "01-lista", info, "perguntas");
  // QUAL-08b: abrir a caixa vai ao servidor uma vez só pela lista (a lista vazia estável não pode recarregar a mais nem a menos)
  const listas = contarRequisicoes(page, "GET", "/v1/canais/perguntas");
  await page.goto("/canais/perguntas");
  await expect(itens).toHaveCount(2);
  await expect(itens.first()).toContainText("Camiseta Perguntas Tamanho M");
  await assentar(page);
  await semNovaRequisicao(page, "GET", ["/v1/canais/perguntas"]);
  expect(listas).toHaveLength(1);

  // ---- a conversa: no celular a lista cede a tela; com o botão de voltar ----
  await itens.first().click();
  const conversa = page.getByTestId("pergunta-thread");
  await expect(conversa).toContainText("Tem no tamanho G?");
  await expect(page.getByTestId("pergunta-anuncio")).toHaveAttribute("href", /produto\.mercadolivre\.com\.br/);
  if (celular) {
    await expect(page.getByTestId("perguntas-lista")).toBeHidden();
    if (hasTouch) await verificaLayout(page, { formularios: true });
    await fotografar(page, "02-conversa", info, "perguntas");
    await page.getByTestId("pergunta-voltar").click();
    await expect(page.getByTestId("perguntas-lista")).toBeVisible();
    await itens.first().click();
  } else {
    await expect(page.getByTestId("pergunta-voltar")).toBeHidden();
    if (hasTouch) await verificaLayout(page, { formularios: true });
    await fotografar(page, "02-conversa", info, "perguntas");
  }

  // ---- aviso de contato: telefone bloqueia o envio antes de falar com o canal ----
  const texto = page.getByTestId("pergunta-texto");
  const enviar = page.getByTestId("pergunta-enviar");
  await texto.fill("Me chama no whatsapp 11 91234 5678 que eu explico.");
  await expect(page.getByTestId("pergunta-contato")).toBeVisible();
  await expect(enviar).toBeDisabled();
  await fotografar(page, "03-contato", info, "perguntas");

  // ---- respostas rápidas: cadastra, o botão aparece na conversa e preenche o campo ----
  await page.getByTestId("rapidas-abrir").click();
  const modal = page.getByTestId("rapidas-modal");
  await modal.getByTestId("rapida-titulo").fill("Prazo e nota");
  await modal.getByTestId("rapida-texto").fill("Temos o tamanho G em pronta entrega e emitimos nota fiscal. O prazo aparece no anúncio, informando o CEP.");
  await modal.getByTestId("rapida-salvar").click();
  await expect(page.getByTestId("rapida-item")).toHaveCount(1);
  if (hasTouch) await verificaLayout(page, { formularios: true });
  await fotografar(page, "04-rapidas", info, "perguntas");
  await page.getByRole("dialog", { name: "Respostas rápidas" }).getByRole("button", { name: "Fechar", exact: true }).last().click(); // o X do cabeçalho e o botão do rodapé têm o mesmo nome
  await page.getByTestId("resposta-rapida").filter({ hasText: "Prazo e nota" }).click();
  await expect(texto).toHaveValue(/pronta entrega/);
  await expect(page.getByTestId("pergunta-contato")).toBeHidden();
  await expect(enviar).toBeEnabled();
  await enviar.click();
  await expect(page.getByText("Resposta publicada no anúncio.").first()).toBeVisible();
  // a primeira pergunta saiu da fila e o Mercado Livre falso tem a resposta
  await expect(itens).toHaveCount(1);
  await expect(itens.first()).toContainText("nota fiscal");
  const noCanal = await (await request.get(`${ml}/__fake/pergunta?id=${criadas[0].ExtID}`)).json();
  expect(noCanal.Estado).toBe("respondida");
  expect(noCanal.Resposta).toContain("pronta entrega");

  // ---- Respondidas e o filtro por anúncio ----
  await page.getByTestId("perguntas-seg-respondidas").click();
  await expect(itens).toHaveCount(1);
  await expect(itens.first()).toHaveAttribute("data-estado", "respondida");
  if (celular) await itens.first().click();
  await expect(page.getByTestId("pergunta-thread")).toContainText("pronta entrega");
  await page.getByTestId("pergunta-filtrar-anuncio").click();
  await expect(page.getByTestId("perguntas-anuncio-chip")).toBeVisible();
  await expect(page.getByTestId("perguntas-seg-perguntas")).toHaveAttribute("aria-pressed", "true");
  await expect(itens).toHaveCount(1); // a segunda pergunta, do mesmo anúncio
  await page.getByTestId("perguntas-anuncio-chip").click();
  await expect(page.getByTestId("perguntas-anuncio-chip")).toHaveCount(0);

  // ---- mensagens pós-venda: o aviso traz a conversa; ao abrir, vira lida; a resposta chega ao comprador ----
  const m1 = await (await request.post(`${ml}/__fake/mensagens`, { data: { Pacote: pacote, De: "5550303", Para: vendedor, Texto: "Bom dia, quando meu pedido chega?" } })).json();
  expect((await avisar("messages", `/messages/${m1.id}`, `m-${m1.id}`)).ok()).toBeTruthy();
  await page.getByTestId("perguntas-seg-mensagens").click();
  const convs = page.getByTestId("conversa-item");
  await recarregarAte(page, () => expect(convs).toHaveCount(1, { timeout: 2000 }), { tentativas: 20, aposRecarregar: () => page.getByTestId("perguntas-seg-mensagens").click() });
  await expect(convs).toHaveCount(1);
  await expect(convs.first()).toContainText("Bom dia, quando meu pedido chega?");
  // fora do celular a primeira conversa já abre sozinha e vira lida: o selo «1 nova» só se vê na lista do celular
  if (celular) await expect(convs.first()).toContainText("1 nova");
  await convs.first().click();
  await expect(page.getByTestId("conversa-thread")).toContainText("quando meu pedido chega");
  if (hasTouch) await verificaLayout(page, { formularios: true });
  await fotografar(page, "05-mensagens", info, "perguntas");
  await page.getByTestId("conversa-texto").fill("Fale pelo site https://minhaloja.com.br/pedido");
  await expect(page.getByTestId("conversa-contato")).toBeVisible();
  await page.getByTestId("conversa-texto").fill("Bom dia! Seu pedido saiu hoje; o rastreio aparece no pedido.");
  await expect(page.getByTestId("conversa-contador")).toContainText("/350");
  await page.getByTestId("conversa-enviar").click();
  await expect(page.getByText("Mensagem enviada ao comprador.").first()).toBeVisible();
  await expect(page.getByTestId("conversa-thread")).toContainText("Seu pedido saiu hoje");
  await expect(page.getByTestId("conversa-texto")).toHaveValue("");
  const noCanalMsgs: string[] = await (await request.get(`${ml}/__fake/mensagens?pacote=${pacote}`)).json();
  expect(noCanalMsgs).toHaveLength(2);
  expect(noCanalMsgs[1]).toContain("Seu pedido saiu hoje");
  // sem permissão de responder pelo Nitrous a tela só lê: coberto no teste Go (403)

  // ---- UX-27: o que falha avisa com «Tentar de novo» (ApiError 500 não é repetido pelo query-client: só a 1ª chamada falha) ----
  const tentarDeNovo = async (erro: Locator) => {
    const tentar = erro.getByRole("button", { name: "Tentar novamente" });
    if (toque) conferirAlturaDeToque((await tentar.boundingBox())?.height ?? 0);
    await tentar.click();
    await expect(erro).toHaveCount(0);
  };

  await test.step("conversa que falha: o erro no lugar da conversa vazia", async () => {
    const f = await falharLista(page, /\/v1\/canais\/mensagens\/[^/?]+\/[^/?]+(\?|$)/, 1);
    await page.goto("/canais/perguntas");
    await page.getByTestId("perguntas-seg-mensagens").click();
    await convs.first().click();
    const erro = page.getByRole("alert").filter({ hasText: "Não foi possível carregar a conversa" });
    await expect(erro).toBeVisible();
    await expect(erro).toContainText("Falha simulada");
    await expect(page.getByTestId("conversa-thread")).not.toContainText("quando meu pedido chega");
    await tentarDeNovo(erro);
    await expect(page.getByTestId("conversa-thread")).toContainText("quando meu pedido chega");
    expect(f.falhas()).toBe(1);
    await f.parar();
  });

  await test.step("respostas rápidas que falham: a faixa no lugar de «Nenhuma resposta rápida ainda»", async () => {
    const f = await falharLista(page, /\/v1\/canais\/respostas-rapidas(\?|$)/, 1);
    await page.goto("/canais/perguntas");
    await page.getByTestId("rapidas-abrir").click();
    const modal = page.getByTestId("rapidas-modal");
    const erro = modal.getByRole("alert").filter({ hasText: "Não foi possível carregar as respostas rápidas" });
    await expect(erro).toBeVisible();
    await expect(modal.getByText("Nenhuma resposta rápida ainda")).toHaveCount(0);
    await tentarDeNovo(erro);
    await expect(modal.getByTestId("rapida-item")).toHaveCount(1);
    expect(f.falhas()).toBe(1);
    await f.parar();
  });

  await test.step("configurações da conta: as tabelas de preço que falham avisam na faixa do campo", async () => {
    const f = await falharLista(page, /\/v1\/tabelas-preco(\?|$)/, 1);
    await page.goto("/canais/configuracoes");
    const preco = page.getByTestId("cfg-preco");
    const erro = preco.getByRole("alert").filter({ hasText: "Não foi possível carregar as tabelas de preço" });
    await expect(erro).toBeVisible();
    // o formulário segue igual: a tabela fica em «Preço de venda do produto»
    await expect(preco.getByLabel("Tabela de preço")).toBeVisible();
    await tentarDeNovo(erro);
    await expect(preco.getByLabel("Tabela de preço").locator('option:not([value=""])')).not.toHaveCount(0);
    expect(f.falhas()).toBe(1);
    await f.parar();
  });

  await test.step("a resposta atrasada de uma pergunta não apaga o texto nem fecha a outra", async () => {
    const [nova]: { ExtID: string }[] = await (await request.post(`${ml}/__fake/perguntas`, {
      data: [{ AnuncioExtID: anuncioId, Texto: "Tem na cor azul?", CompradorExtID: "5550404", CriadaEm: new Date().toISOString() }], // data-real: pergunta nova, a mais recente da fila
    })).json();
    expect((await avisar("questions", `/questions/${nova.ExtID}`, `q-${nova.ExtID}`)).ok()).toBeTruthy();
    await page.goto("/canais/perguntas");
    await recarregarAte(page, () => expect(itens).toHaveCount(2, { timeout: 2000 }), { tentativas: 20 });
    let liberar!: () => void;
    const segura = new Promise<void>((r) => (liberar = r));
    const envio = /\/v1\/canais\/perguntas\/[^/]+\/responder$/;
    await page.route(envio, async (rota) => {
      await segura;
      await rota.continue();
    });
    await itens.filter({ hasText: "nota fiscal" }).click();
    await texto.fill("Sim, a nota fiscal segue com o pedido.");
    await enviar.click();
    if (celular) await page.getByTestId("pergunta-voltar").click();
    await itens.filter({ hasText: "cor azul" }).click();
    await texto.fill("Rascunho da segunda pergunta");
    const resposta = page.waitForResponse(envio);
    liberar();
    await resposta;
    await assentar(page);
    await expect(texto).toHaveValue("Rascunho da segunda pergunta");
    await expect(page.getByTestId("pergunta-thread")).toContainText("cor azul");
    await page.unroute(envio);
  });

  await test.step("excluir resposta rápida: o celular confirma, o computador exclui direto", async () => {
    await page.goto("/canais/perguntas");
    await page.getByTestId("rapidas-abrir").click();
    const excluir = page.getByTestId("rapidas-modal").getByRole("button", { name: "Excluir Prazo e nota" });
    await excluir.click();
    if (celular) {
      const confirmacao = page.getByRole("dialog", { name: "Excluir resposta rápida?" });
      await confirmacao.getByRole("button", { name: "Cancelar" }).click();
      await expect(confirmacao).toHaveCount(0);
      await expect(page.getByTestId("rapida-item")).toHaveCount(1);
      await excluir.click();
      await confirmacao.getByRole("button", { name: "Excluir resposta", exact: true }).click();
    }
    await expect(page.getByTestId("rapida-item")).toHaveCount(0);
  });
});
