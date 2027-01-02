import { expect, test, type Locator, type Page } from "@playwright/test";
import { hoje, somarDias } from "./datas";
import { empresaPorApi } from "./helpers/api-empresa";
import { API_BASE as base } from "./helpers/ambiente";
import { entrar } from "./helpers/empresa";
import { assentar } from "./helpers/esperas";
import { miniatura } from "./helpers/foto";
import { aplicarTema, emTodasAsLarguras, linhasDoTexto, semArrastar, semRolagemLateral } from "./helpers/layout";
import { perfil } from "./helpers/perfil";
import { TEMPO } from "./helpers/tempos";
import { abrirSecao } from "./helpers/pedido-celular";

// FOTO-64: as telas que ainda mostravam o produto só pelo nome. Cada uma com um produto com foto e um sem (a caixa padrão), miniatura de
// 40 px e sem rolagem lateral, nos 6 perfis, claro e escuro. O cartão do anúncio e a publicação são conferidos em mobile-canais-publicar.
// As medições (linhas do nome, corte, folga em volta da foto e dos botões) provam os acertos da revisão do pacote.

// data-real-arquivo: o painel e os relatórios abrem no mês corrente, o roteiro abre no dia e «não levou» conta os últimos 90 dias do
// servidor; todas as datas do preparo saem de hoje() e nenhuma asserção escreve uma data

// PNG de 1×1 pixel: basta para o servidor gerar a miniatura
const PNG = Buffer.from("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg==", "base64");
const COM_FOTO = "Parafusadeira de impacto a bateria com maleta e dois carregadores";
const SEM_FOTO = "Fita isolante";

test("foto do produto nas telas que faltavam", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.outro(420_000));
  const { toque } = perfil(info);
  const api = await empresaPorApi(request, { prefixo: "foto64", empresa: "Foto 64 E2E", nome: "Dono Foto", base }, info);
  const { email, get, post, cabecalho } = api;
  const loja = (await get("/lojas"))[0].id;
  const tabela = (await get("/tabelas-preco")).find((t: { padrao: boolean }) => t.padrao);
  const unidade = (await get("/unidades")).find((u: { sigla: string }) => u.sigla === "UN").id;
  const produto = (nome: string, valor: string, extra: object = {}) =>
    post("/produtos", { nome, unidade_id: unidade, custo: "5,00", precos: [{ tabela_id: tabela.id, valor }], lojas: [{ loja_id: loja, atual: "500" }], ...extra });
  const enviarFoto = async (id: string) => {
    const r = await request.post(`${base}/v1/produtos/${id}/fotos`, { headers: cabecalho, multipart: { arquivo: { name: "produto.png", mimeType: "image/png", buffer: PNG } } });
    expect(r.ok(), await r.text()).toBeTruthy();
  };
  const com = await produto(COM_FOTO, "199.90", { lojas: [{ loja_id: loja, minimo: "900", maximo: "999", atual: "500" }] }); // abaixo do mínimo: alerta de estoque
  const sem = await produto(SEM_FOTO, "7.90");
  await enviarFoto(com.id);
  const lotado = await produto("Cola em lote com foto", "12.00", {
    lojas: [{ loja_id: loja, atual: "0" }],
    controle_lote: { ativo: true, alerta_dias: 30, saida: "fefo", vencido: "bloquear", validade_obrigatoria: true },
  });
  await enviarFoto(lotado.id);
  await post("/ajustes-estoque", { tipo: "entrada", itens: [{ item_id: lotado.id, quantidade: "10", lote: "R1", validade: somarDias(hoje(), 45) }] });

  const cliente = (await post("/clientes", { tipo_pessoa: "PF", nome: "Ferragens do Centro", documento: "52998224725" })).id;
  const venda = await post("/vendas", { cliente_id: cliente, data: hoje(), itens: [{ item_id: com.id, quantidade: "1" }, { item_id: sem.id, quantidade: "3" }] });
  await post("/modelos-pedido", { etapa: "venda", nome: "Reposição", itens: [{ item_id: com.id, quantidade: "1" }, { item_id: sem.id, quantidade: "3" }] });
  await post(`/tabelas-preco/${tabela.id}/regras`, { escopo: "item", item_id: com.id, qtd_minima: "10", tipo_ajuste: "percentual", valor: "-5", ativo: true });
  await post("/promocoes", { nome: "Semana da obra", tipo: "percentual", escopo: "item", valor: "10", prioridade: 1, alvos: [{ item_id: com.id }, { item_id: sem.id }] });

  // Cliente 360: levou os dois em duas compras e nenhum na última; a visita é hoje, no roteiro de um vendedor
  const vendedor = (await post("/funcionarios", { nome: "Ana Visitas", lojas: [loja], acesso: { permitir: false } })).id;
  const visitado = (await post("/clientes", { tipo_pessoa: "PF", nome: "Obra da Serra", vendedor_id: vendedor })).id;
  for (const dias of [-40, -25]) await post("/vendas", { cliente_id: visitado, data: somarDias(hoje(), dias), itens: [{ item_id: com.id, quantidade: "1" }, { item_id: sem.id, quantidade: "2" }] });
  await post("/vendas", { cliente_id: visitado, data: somarDias(hoje(), -10), itens: [{ item_id: lotado.id, quantidade: "1" }] });
  await post("/rotas-visita", { vendedor_id: vendedor, data: hoje(), paradas: [{ cliente_id: visitado }] });

  // preços de concorrentes: os dois produtos ligados e um sem ligação
  const concorrente = (await post("/precos-concorrentes/empresas", { nome: "Atacado Vizinho" })).id;
  const envio = (await post("/precos-concorrentes/envios", { empresa_id: concorrente, tipo: "manual", valido_de: hoje() })).id;
  await post(`/precos-concorrentes/envios/${envio}/gravar`, {
    linhas: [
      { item_id: com.id, nome: COM_FOTO, preco_centavos: 18990, qtd: 1, unidade: "un" },
      { item_id: sem.id, nome: SEM_FOTO, preco_centavos: 690, qtd: 1, unidade: "un" },
      { nome: "Trena de outra loja", preco_centavos: 1500, qtd: 1, unidade: "un" },
    ],
  });
  await post("/painel/layouts", {
    nome: "Fotos",
    padrao: true,
    itens: [
      { uid: "prod", tipo: "produtos_top", tamanho: "M", opcoes: {} },
      { uid: "alerta", tipo: "estoque_alerta", tamanho: "M", opcoes: {} },
    ],
  });

  await entrar(page, email, { exato: true, titulo: "Dono" });

  // só a cópia visível: no tablet, a tabela responsiva repete a coluna secundária sob a principal e esconde uma das duas
  const celula = (escopo: Locator | Page, nome: string) => escopo.locator(".lp-cel:visible, .lp:visible").filter({ hasText: nome }).first();
  const larguraDaJanela = () => page.viewportSize()!.width;
  /** O nome ocupa no máximo duas linhas; `inteiro`: também não pode sobrar trecho escondido. */
  const ateDuasLinhas = async (nome: Locator, onde: string, inteiro = true) => {
    await expect.poll(async () => (await linhasDoTexto(nome)).linhas, { message: `${onde}: linhas do nome` }).toBeLessThanOrEqual(2);
    if (inteiro) expect((await linhasDoTexto(nome)).cortado, `${onde}: nome cortado`).toBe(false);
  };
  /** Na tabela, a foto não encosta em cima nem embaixo da linha (em cartões não há célula). */
  const folgaDaFoto = async (alvo: Locator, onde: string) => {
    const folgas = await alvo.getByTestId("campo-foto").evaluate((e) => {
      const td = e.closest("td");
      if (!td) return [];
      const foto = e.getBoundingClientRect();
      const celula = td.getBoundingClientRect();
      return [foto.top - celula.top, celula.bottom - foto.bottom];
    });
    for (const folga of folgas) expect(folga, `${onde}: foto encostada na linha`).toBeGreaterThanOrEqual(5);
  };
  type Medir = (largura: number) => Promise<void>;
  /** O par com e sem foto, a página sem rolagem lateral e as capturas (1920 e 1366 no computador; a janela do perfil no toque). */
  const conferir = async (onde: string, escopo: Locator | Page, nomeSem: string | null = SEM_FOTO, nomeCom = COM_FOTO, cabe?: Locator, medir?: Medir) => {
    await miniatura(celula(escopo, nomeCom), onde);
    if (nomeSem) await miniatura(celula(escopo, nomeSem), `${onde}, sem foto`, false);
    await capturar(onde, cabe, medir);
  };
  /** `cabe`: a tabela que não pode empurrar coluna para fora (o nome comprido quebra a linha). No celular ela vira cartões. */
  const capturar = async (onde: string, cabe?: Locator, medir?: Medir) => {
    await semRolagemLateral(page, { repetir: true, mensagem: `rolagem lateral: ${onde}` });
    await emTodasAsLarguras(
      page,
      async ({ width, tema }) => {
        await assentar(page);
        if (cabe && (await cabe.count())) await semArrastar(cabe, `${onde} em ${width} px`);
        await medir?.(width);
        await info.attach(`${onde}-${width}-${tema}`, { body: await page.screenshot(), contentType: "image/png" });
      },
      toque ? { larguras: [larguraDaJanela()], redimensionar: false } : { larguras: [1920, 1366] },
    );
    await aplicarTema(page, "light");
  };

  // ---- painel ----
  await page.goto("/painel"); // no celular o painel completo (CEL-03); nos demais, é o mesmo Painel do Início
  const barra = page.locator(".pn-row-foto").filter({ hasText: COM_FOTO }).first();
  await miniatura(barra, "painel, produtos mais vendidos");
  const alerta = page.locator("button.pn-item").filter({ hasText: COM_FOTO });
  await miniatura(alerta, "painel, estoque em alerta");
  // «un» não se escreve
  await expect(alerta).toContainText("mínimo 900");
  for (const quadro of [barra, alerta]) await expect(quadro).not.toContainText(/\d un\b/);
  await capturar("painel", undefined, async (largura) => {
    for (const nome of [barra.locator(".nm .tx"), alerta.locator(".l1")]) {
      // nas janelas estreitas o limite de duas linhas pode encerrar o nome com reticências
      await ateDuasLinhas(nome, `painel em ${largura} px`, largura >= 1024);
      if (largura < 500) expect((await linhasDoTexto(nome)).linhas, "o nome quebra em duas linhas").toBe(2);
    }
  });

  // ---- garantia ----
  await page.goto("/vendas/garantia");
  await page.getByTestId("garantia-numero").fill(String(venda.numero_venda));
  await expect(page.getByTestId("linha-garantia").first()).toBeVisible();
  await conferir("garantia", page);

  // ---- conta da venda ----
  await page.goto(`/vendas/${venda.id}`);
  await abrirSecao(page, info, "Conta da venda");
  await conferir("conta-da-venda", page, SEM_FOTO, COM_FOTO, page.getByRole("table", { name: "Por item" }));

  // ---- modelos ----
  await page.goto("/vendas/auxiliares?aba=modelos");
  await page.getByRole("button", { name: "Editar Reposição" }).click();
  const modelo = page.getByTestId("modelo-itens");
  await conferir("modelo-de-venda", modelo);

  // ---- regras de preço e promoções ----
  await page.goto("/itens/auxiliares");
  await page.getByRole("button", { name: `Regras de preço de ${tabela.nome}` }).click();
  const daRegra = celula(page, COM_FOTO).locator(".lp-cel-tx");
  await expect(daRegra).toHaveText(COM_FOTO);
  await conferir("regras-de-preco", page, null, COM_FOTO, page.getByRole("table", { name: `Regras de preço · ${tabela.nome}` }), async (largura) => {
    if (largura >= 800) await ateDuasLinhas(daRegra, `regras de preço em ${largura} px`);
  });
  await page.goto("/itens/promocoes");
  await conferir("promocoes", page.locator(".promo-vale:visible").first(), SEM_FOTO, COM_FOTO, page.getByRole("table", { name: "Promoções" }));

  // ---- relatórios ----
  await page.goto("/relatorios/vendas/produtos-vendidos");
  await conferir("relatorio-produtos-vendidos", page);
  await page.goto("/relatorios/estoque/estoque");
  await conferir("relatorio-estoque", page);

  // ---- rastreio do lote ----
  await page.goto("/estoque/lotes");
  if (perfil(info).celular) {
    // no celular o rastreio é uma ação da folha aberta pela linha do lote
    await page.getByTestId("lote-vencer").filter({ hasText: "Cola em lote com foto" }).filter({ hasText: "Lote R1" }).getByRole("button").click();
    await page.getByRole("button", { name: "Rastrear lote", exact: true }).click();
  } else {
    await page.getByRole("button", { name: "Rastrear o lote R1 de Cola em lote com foto" }).click();
  }
  await conferir("rastreio-do-lote", page.getByTestId("rastreio-lote"), null, "Cola em lote com foto", undefined, async (largura) => {
    const folgas = await page.locator(".rastro-cab").evaluate((cab) => {
      const botoes = [...cab.querySelectorAll("button")].map((b) => b.getBoundingClientRect());
      return [Math.min(...botoes.map((r) => r.top)) - cab.previousElementSibling!.getBoundingClientRect().bottom, cab.nextElementSibling!.getBoundingClientRect().top - Math.max(...botoes.map((r) => r.bottom))];
    });
    for (const folga of folgas) expect(folga, `botões do rastreio colados em ${largura} px`).toBeGreaterThan(0);
  });

  // ---- preços dos concorrentes ----
  await page.goto("/itens/precos-concorrentes");
  await conferir("precos-concorrentes", page, SEM_FOTO, COM_FOTO, undefined, () => folgaDaFoto(celula(page, COM_FOTO), "preços dos concorrentes"));
  await page.getByTestId("precos-sem-ligacao").click();
  await miniatura(celula(page, "Trena de outra loja"), "produto sem ligação", false);
  await capturar("precos-sem-ligacao", undefined, () => folgaDaFoto(celula(page, "Trena de outra loja"), "produto sem ligação"));

  // ---- Cliente 360, pelo roteiro ----
  await page.goto("/vendas/crm-campo");
  await page.getByRole("button", { name: "Ver Obra da Serra" }).click();
  const naoLevou = page.getByTestId("crm-nao-levou");
  await miniatura(naoLevou.locator("li").filter({ hasText: COM_FOTO }), "Cliente 360");
  await miniatura(naoLevou.locator("li").filter({ hasText: SEM_FOTO }), "Cliente 360, sem foto", false);
  await naoLevou.scrollIntoViewIfNeeded();
  await capturar("cliente-360");

  // ---- preços no app do vendedor: lista, ranking e conferência do encarte ----
  if (toque) {
    await page.goto("/campo/precos");
    await page.getByTestId("precos-empresa").selectOption({ label: "Atacado Vizinho" });
    await page.getByRole("button", { name: "Texto", exact: true }).click();
    await page.getByTestId("precos-texto").fill(`${COM_FOTO} ... 179,90\n${SEM_FOTO} ... 6,49`);
    await page.getByTestId("precos-ler").click();
    const lidas = page.getByTestId("precos-linha");
    await expect(lidas).toHaveCount(2);
    await miniatura(lidas.first(), "conferência do encarte");
    await miniatura(lidas.nth(1), "conferência do encarte, sem foto", false);
    await capturar("vendedor-conferencia", undefined, async (largura) => {
      for (const linha of [lidas.first(), lidas.nth(1)]) {
        const foto = (await linha.getByTestId("campo-foto").boundingBox())!;
        const etiqueta = (await linha.locator(".pc-tag").first().boundingBox())!;
        expect(etiqueta.x, `etiqueta ao lado da foto em ${largura} px`).toBeGreaterThanOrEqual(foto.x + foto.width);
        expect(etiqueta.y, `etiqueta na linha da foto em ${largura} px`).toBeLessThan(foto.y + foto.height);
      }
    });
    await page.getByRole("tab", { name: "Consultar produto" }).or(page.getByRole("button", { name: "Consultar produto" })).first().click();
    const item = (nome: string) => page.locator(".pc-rank li").filter({ hasText: nome }).first();
    await miniatura(item(COM_FOTO), "preços no app do vendedor");
    await miniatura(item(SEM_FOTO), "preços no app do vendedor, sem foto", false);
    await capturar("vendedor-precos", undefined, (largura) => ateDuasLinhas(item(COM_FOTO).locator("b"), `consulta de preços em ${largura} px`, false));
    await page.goto(`/campo/precos/${com.id}`);
    const nosso = page.locator(".pc-nosso").getByTestId("campo-foto");
    await expect(nosso.locator("img")).toBeVisible();
    await capturar("vendedor-ranking");
  }
});
