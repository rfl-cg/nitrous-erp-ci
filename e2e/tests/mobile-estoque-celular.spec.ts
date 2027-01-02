// CEL-12: estoque no celular — movimentações dia a dia, ajuste com confirmação, transferência (envio e recebimento parcial),
// contagem (inclusive sem sinal e reabertura com fila pendente), lotes/etiquetas/rastreio e permissões (custo e ações ocultas).
import { expect, test } from "@playwright/test";
import { API_BASE as base } from "./helpers/ambiente";
import { empresaPorApi } from "./helpers/api-empresa";
import { escolherOpcaoToque } from "./helpers/campos";
import { entrar, SENHA } from "./helpers/empresa";
import { definirQtdEstoque, escolherDestinoTransferencia, salvarTransferencia } from "./helpers/estoque-celular";
import { aplicarTema, semRolagemLateral, TEMAS, verificaLayout } from "./helpers/layout";
import { perfil } from "./helpers/perfil";
import { gavetaDoMenu } from "./helpers/navegacao";
import { contarRequisicoes, segurarRequisicao } from "./helpers/requisicoes";
import { TEMPO } from "./helpers/tempos";

const NOME_BUSCA = "Buscar produto por nome, código ou leitor";

test("movimentações, ajuste com confirmação, transferência com recebimento parcial e lotes no celular", async ({ page, request }, info) => {
  test.skip(!perfil(info).celular, "teste exclusivo da vista de celular (CEL-12)");
  test.setTimeout(TEMPO.fluxoMuitoLongo);

  // Primeira loja por NOME («Alpha Estoque») é a loja ativa após o login; a segunda fica em ordem posterior («Zona Sul Estoque»)
  const api = await empresaPorApi(request, { prefixo: "estcel", empresa: "Alpha Estoque", nome: "Dona Estoque", base }, info);
  const lojas = await api.get("/lojas");
  const lojaA = lojas[0].id as string;
  const lojaB = (await api.post("/lojas", { nome: "Zona Sul Estoque" })).id as string;
  const unidade = (await api.get("/unidades"))[0].id as string;

  const cfg = await api.get("/estoque/configuracoes");
  await api.put("/estoque/configuracoes", { ...cfg, transferencia_transito: true });

  const arroz = await api.post("/produtos", {
    nome: "Arroz Integral Tipo 1 5 kg",
    codigo: "ARR-CEL-1",
    unidade_id: unidade,
    custo: "15,00",
    valor_venda: "29,90",
    lojas: [{ loja_id: lojaA, atual: "20" }],
  });
  const iogurte = await api.post("/produtos", {
    nome: "Iogurte Natural 170 g",
    codigo: "IOG-CEL-1",
    unidade_id: unidade,
    custo: "4,00",
    valor_venda: "7,50",
    lojas: [{ loja_id: lojaA, atual: "0" }],
    controle_lote: { ativo: true, alerta_dias: 30, saida: "fefo", vencido: "bloquear", validade_obrigatoria: true },
  });
  // Lotes com datas fixas (um vencido em 2020 e outro válido em 2099: independe da data real de hoje)
  await api.post("/ajustes-estoque", { tipo: "entrada", itens: [{ item_id: iogurte.id, quantidade: "12", lote: "L-VENC-01", validade: "2020-01-15" }] });
  await api.post("/ajustes-estoque", { tipo: "entrada", itens: [{ item_id: iogurte.id, quantidade: "30", lote: "L-OK-99", validade: "2099-06-30" }] });

  await entrar(page, api.email, { exato: true, titulo: "Dona", aguardarSaida: true });

  // 1. Movimentações dia a dia: sinal + palavra, loja, quem, documento que abre, filtros e 390/360 claro/escuro
  await page.goto("/estoque/movimentacoes");
  await expect(page.getByRole("heading", { level: 1, name: "Movimentações" })).toBeVisible();
  const primeiroMov = page.getByTestId("movimento").first();
  await expect(primeiroMov).toBeVisible();
  await expect(primeiroMov).toContainText(/Entrada|Saída/);
  await expect(primeiroMov).toContainText(/\+|−/);
  await expect(primeiroMov).toContainText("Alpha Estoque");
  for (const tema of TEMAS) {
    await aplicarTema(page, tema);
    await semRolagemLateral(page, { mensagem: `movimentacoes (${tema})` });
    await verificaLayout(page, { minimo: 44 });
  }
  await aplicarTema(page, "light");

  // Abrir documento a partir da movimentação
  await primeiroMov.click();
  const folhaMov = page.getByTestId("folha-movimento");
  await expect(folhaMov).toBeVisible();
  await folhaMov.getByRole("button", { name: "Abrir documento" }).click();
  await expect(page).toHaveURL(/\/estoque\/ajustes/);
  await expect(page.getByTestId("folha-ajuste")).toBeVisible();

  // 2. Novo ajuste com confirmação mostrando o que vai mudar no saldo
  await page.goto("/estoque/ajustes/novo");
  await escolherOpcaoToque(page, true, NOME_BUSCA, "Arroz Integral", /Arroz Integral Tipo 1 5 kg/);
  await definirQtdEstoque(page, true, "Arroz Integral Tipo 1 5 kg", "5");
  await page.getByLabel("Observações", { exact: true }).fill("Entrada conferida no celular");
  await page.getByTestId("salvar-ajuste").click();
  const confAjuste = page.getByTestId("folha-confirmar-ajuste");
  await expect(confAjuste).toBeVisible();
  await expect(confAjuste).toContainText("+5");
  await expect(confAjuste).toContainText("25");
  await confAjuste.getByTestId("confirmar-ajuste").click();
  await expect(page.getByText(/Ajuste nº \d+ salvo/)).toBeVisible();

  // 3. Transferência entre lojas: envio + recebimento parcial com motivo
  await page.goto("/estoque/transferencias/nova");
  await expect(page.getByTestId("tr-origem-nome")).toHaveText("Alpha Estoque");
  await escolherDestinoTransferencia(page, true, "Zona Sul Estoque");
  await escolherOpcaoToque(page, true, NOME_BUSCA, "Arroz Integral", /Arroz Integral Tipo 1 5 kg/);
  await definirQtdEstoque(page, true, "Arroz Integral Tipo 1 5 kg", "10");
  await salvarTransferencia(page, true);
  await expect(page.getByText(/Transferência nº \d+ salva/)).toBeVisible();

  await page.goto("/estoque/transferencias");
  await page.getByRole("button", { name: /Transferência nº/ }).first().click();
  const folhaTr = page.getByTestId("folha-transferencia");
  await expect(folhaTr.getByTestId("situacao-detalhe")).toHaveText("Em trânsito");
  await folhaTr.getByTestId("receber-transferencia").click();
  await folhaTr.getByTestId("qtd-recebida").fill("8");
  await folhaTr.getByTestId("motivo-recebimento").fill("2 sacos avariados no transporte");
  await folhaTr.getByTestId("confirmar-recebimento").click();
  await expect(folhaTr.getByTestId("situacao-detalhe")).toHaveText("Recebida com divergência");
  await expect(folhaTr.getByTestId("divergencia-item")).toContainText("Recebido parcial: 8 de 10");

  // Saldos conferidos via API (25 - 10 = 15 na origem; 8 no destino)
  const prodFinal = await api.get(`/produtos/${arroz.id}`);
  const saldoLoja = (id: string) => Number(prodFinal.lojas.find((l: { loja_id: string }) => l.loja_id === id)?.atual ?? 0);
  expect(saldoLoja(lojaA)).toBe(15);
  expect(saldoLoja(lojaB)).toBe(8);

  // 4. Lotes e validade: vencidos primeiro, seleção para etiquetar e rastreio
  await page.goto("/estoque/lotes");
  await expect(page.getByRole("heading", { level: 1, name: "Lotes e validade" })).toBeVisible();
  await page.getByRole("button", { name: "Todos", exact: true }).click();
  const lotesLinhas = page.getByTestId("lote-vencer");
  await expect(lotesLinhas.first()).toContainText("L-VENC-01");
  await expect(lotesLinhas.first()).toContainText("Vencido");
  await semRolagemLateral(page, { mensagem: "lotes no celular" });
  // Modo seleção múltipla para etiquetar
  await page.getByRole("button", { name: "Mais ações" }).click();
  await page.getByRole("button", { name: "Selecionar para etiquetar" }).click();
  await expect(page.getByTestId("etiquetar-lotes-selecionados")).toBeVisible();
});

test("contagem offline com reabertura mantendo fila pendente e sincronização ao reconectar", async ({ page, context, request }, info) => {
  test.skip(!perfil(info).celular, "teste exclusivo da vista de celular (CEL-12)");
  test.setTimeout(TEMPO.fluxoLongo);

  const api = await empresaPorApi(request, { prefixo: "ctoff", empresa: "Alpha Contagem", nome: "Dona Contagem", base }, info);
  const loja = (await api.get("/lojas"))[0].id as string;
  const unidade = (await api.get("/unidades"))[0].id as string;
  await api.post("/produtos", {
    nome: "Feijão Carioca 1 kg",
    codigo: "FEJ-OFF-1",
    codigo_barras: "7891234567895",
    unidade_id: unidade,
    custo: "8,00",
    valor_venda: "12,00",
    lojas: [{ loja_id: loja, atual: "40" }],
  });
  const contagem = await api.post("/contagens", { nome: "Corredor Offline", area: "Corredor 2" });

  await entrar(page, api.email, { exato: true, titulo: "Dona", aguardarSaida: true });

  // Abre /campo/contagem online (carrega contagem aberta e aquece busca do produto no aparelho)
  await page.goto("/campo/contagem");
  await expect(page.getByTestId("contagem")).toBeVisible();
  await page.getByTestId("contagem-codigo").fill("7891234567895");
  await page.getByTestId("contagem-buscar").click();
  await expect(page.getByTestId("contagem-lido-nome")).toContainText("Feijão Carioca 1 kg");
  // Contagem cega: nunca mostra saldo do sistema (40)
  await expect(page.getByTestId("contagem")).not.toContainText(/no sistema|saldo/i);
  await page.getByRole("button", { name: "Outro produto" }).click();

  // Fica sem sinal, registra leitura na fila offline e REABRE a página ainda sem sinal
  await context.setOffline(true);
  await page.evaluate(() => window.dispatchEvent(new Event("offline")));
  await expect(page.getByTestId("contagem-sem-sinal")).toBeVisible();

  await page.getByTestId("contagem-codigo").fill("7891234567895");
  await page.getByTestId("contagem-buscar").click();
  await expect(page.getByTestId("contagem-lido-nome")).toContainText("Feijão Carioca 1 kg");
  await page.getByTestId("contagem-qtd").fill("38");
  await page.getByTestId("contagem-gravar").click();
  await expect(page.getByTestId("contagem-espera")).toContainText("Feijão Carioca 1 kg");
  await expect(page.getByTestId("contagem-espera")).toContainText("aguardando conexão");

  // Reabrir mantendo fila pendente intacta (mesmas chaves e fila)
  await page.goto("/campo/contagem");
  await expect(page.getByTestId("contagem-espera")).toContainText("Feijão Carioca 1 kg");

  // Reconecta e verifica envio automático + revisão e fechamento na tela de Contagens
  await context.setOffline(false);
  await page.evaluate(() => window.dispatchEvent(new Event("online")));
  await expect(page.getByTestId("contagem-espera")).toHaveCount(0, { timeout: 20_000 });
  await expect(page.getByTestId("contagem-hist-item")).toContainText("Feijão Carioca 1 kg");

  await page.goto(`/estoque/contagens/${contagem.id}`);
  await expect(page.getByRole("heading", { level: 1 })).toContainText("Contagem nº 1");
  await expect(page.getByTestId("contagem-item")).toContainText("Feijão Carioca 1 kg");
  await expect(page.getByTestId("contagem-item")).toContainText("−2");
  await page.getByTestId("contagem-fechar").click();
  await page.getByRole("dialog").getByRole("button", { name: "Fechar contagem" }).click();
  await expect(page.getByTestId("contagem-status")).toHaveText("Fechada");
});

test("permissões no celular: sem ver custos e sem criar ajuste/transferência esconde custo e ações", async ({ page, request }, info) => {
  test.skip(!perfil(info).celular, "teste exclusivo da vista de celular (CEL-12)");
  test.setTimeout(TEMPO.fluxoLongo);

  const api = await empresaPorApi(request, { prefixo: "estperm", empresa: "Alpha Permissões", nome: "Admin Perm", base }, info);
  const loja = (await api.get("/lojas"))[0].id as string;
  const unidade = (await api.get("/unidades"))[0].id as string;
  const prod = await api.post("/produtos", {
    nome: "Café Torrado 500 g",
    codigo: "CAF-PERM-1",
    unidade_id: unidade,
    custo: "18,50",
    valor_venda: "32,00",
    lojas: [{ loja_id: loja, atual: "10" }],
  });
  await api.post("/ajustes-estoque", { tipo: "entrada", itens: [{ item_id: prod.id, quantidade: "4" }] });

  // Cria usuário apenas com leitura de movimentações e ajustes (sem relatorios.custos.ver, sem criar ajuste/transferência)
  const grupo = await api.post("/grupos-acesso", {
    nome: "Leitor Estoque",
    permissoes: ["estoque.movimentacoes.ver", "estoque.ajustes.ver"],
  });
  const emailLeitor = `leitor.est.${Date.now()}.${info.project.name}@nitrous.test`;
  await api.post("/funcionarios", {
    nome: "Leitor Estoque",
    email: emailLeitor,
    lojas: [loja],
    horario: { entrada: "00:00", inicio_almoco: "12:00", fim_almoco: "12:00", saida: "23:59", dias: [0, 1, 2, 3, 4, 5, 6] },
    acesso: { permitir: true, grupo_id: grupo.id, senha: SENHA },
  });

  await entrar(page, emailLeitor, { exato: true, senha: SENHA, aguardarSaida: true });

  // Movimentações: não mostra custo nem «Novo ajuste» em Mais ações
  await page.goto("/estoque/movimentacoes");
  await expect(page.getByTestId("movimento").first()).toBeVisible();
  await expect(page.getByTestId("movimento").first()).not.toContainText("Custo");
  await expect(page.getByTestId("movimento").first()).not.toContainText("18,50");
  await page.getByRole("button", { name: "Mais ações" }).click();
  await expect(page.getByRole("button", { name: "Novo ajuste" })).toHaveCount(0);
  await page.keyboard.press("Escape");

  // Ajustes: sem botão «Novo ajuste»
  await page.goto("/estoque/ajustes");
  await expect(page.getByRole("button", { name: "Novo ajuste" })).toHaveCount(0);

  // Custos por loja: bloqueado sem relatorios.custos.ver
  await page.goto("/estoque/custos");
  await expect(page.getByText("Sem permissão para ver custos")).toBeVisible();
});

test("código lido sem casamento exato não entra no ajuste, e girar o aparelho mantém o que foi digitado", async ({ page, request }, info) => {
  test.skip(!perfil(info).celular, "teste exclusivo da vista de celular (CEL-12)");
  test.setTimeout(TEMPO.fluxoLongo);

  const api = await empresaPorApi(request, { prefixo: "estgiro", empresa: "Alpha Leitura", nome: "Dona Leitura", base }, info);
  const loja = (await api.get("/lojas"))[0].id as string;
  const unidade = (await api.get("/unidades"))[0].id as string;
  await api.post("/produtos", { nome: "Vinagre de Maçã 750 ml", codigo: "VIN-GIRO-10", unidade_id: unidade, custo: "6,00", valor_venda: "11,00", lojas: [{ loja_id: loja, atual: "3" }] });
  await entrar(page, api.email, { exato: true, titulo: "Dona", aguardarSaida: true });

  await page.goto("/estoque/ajustes/novo");
  const ler = async (codigo: string) => {
    await page.getByTestId("est-ler-codigo").click();
    const campo = page.getByRole("textbox", { name: "Digitar o código" });
    await campo.fill(codigo);
    await campo.press("Enter");
  };
  const linha = page.getByRole("group", { name: "Quantidade de Vinagre de Maçã 750 ml" });

  // «VIN-GIRO-1» é começo de «VIN-GIRO-10»: parecido não entra
  await ler("VIN-GIRO-1");
  await expect(page.getByText("Produto não encontrado para o código «VIN-GIRO-1».")).toBeVisible();
  await expect(page.getByRole("button", { name: "Buscar produto", exact: true })).toBeVisible();
  await expect(linha).toHaveCount(0);

  await ler("VIN-GIRO-10");
  await expect(linha).toBeVisible();
  await definirQtdEstoque(page, true, "Vinagre de Maçã 750 ml", "5");
  await page.getByLabel("Observações", { exact: true }).fill("Conferido antes de girar");

  // deitado, o aparelho passa a usar a vista de tablet: a linha e a observação continuam
  const emPe = page.viewportSize()!;
  await page.setViewportSize({ width: 844, height: 390 });
  await expect(page.getByRole("textbox", { name: "Quantidade de Vinagre de Maçã 750 ml" })).toHaveValue("5");
  await expect(page.getByRole("textbox", { name: "Observações" })).toHaveValue("Conferido antes de girar");
  await page.setViewportSize(emPe);
  await expect(linha).toContainText("5");
  await expect(page.getByLabel("Observações", { exact: true })).toHaveValue("Conferido antes de girar");

  // toque duplo na confirmação registra um ajuste só
  await page.getByTestId("salvar-ajuste").click();
  await page.getByTestId("folha-confirmar-ajuste").getByTestId("confirmar-ajuste").dblclick();
  await expect(page.getByText(/Ajuste nº \d+ salvo/)).toBeVisible();
  expect((await api.get("/ajustes-estoque")).total).toBe(1);

  // filtro do livro: só entradas neste período, «Saídas» fica vazio
  await page.goto("/estoque/movimentacoes");
  await expect(page.getByTestId("movimento").first()).toContainText("Entrada");
  await page.getByRole("button", { name: "Saídas", exact: true }).click();
  await expect(page.getByTestId("movimento")).toHaveCount(0);
  await page.getByRole("button", { name: "Entradas", exact: true }).click();
  await expect(page.getByTestId("movimento").first()).toBeVisible();
});

test("contagem fechada é desfeita no celular e lotes marcados geram etiquetas", async ({ page, request }, info) => {
  test.skip(!perfil(info).celular, "teste exclusivo da vista de celular (CEL-12)");
  test.setTimeout(TEMPO.fluxoLongo);

  const api = await empresaPorApi(request, { prefixo: "estdesf", empresa: "Alpha Desfazer", nome: "Dona Desfazer", base }, info);
  const loja = (await api.get("/lojas"))[0].id as string;
  const unidade = (await api.get("/unidades"))[0].id as string;
  const sal = await api.post("/produtos", { nome: "Sal Refinado 1 kg", codigo: "SAL-DESF-1", unidade_id: unidade, custo: "2,00", valor_venda: "4,00", lojas: [{ loja_id: loja, atual: "10" }] });
  const queijo = await api.post("/produtos", {
    nome: "Queijo Minas 500 g",
    codigo: "QUE-DESF-1",
    unidade_id: unidade,
    custo: "12,00",
    valor_venda: "22,00",
    lojas: [{ loja_id: loja, atual: "0" }],
    controle_lote: { ativo: true, alerta_dias: 30, saida: "fefo", vencido: "bloquear", validade_obrigatoria: true },
  });
  for (const lote of ["L-A", "L-B"]) await api.post("/ajustes-estoque", { tipo: "entrada", itens: [{ item_id: queijo.id, quantidade: "3", lote, validade: "2099-06-30" }] });
  const campo = (c: string, y: number) => ({ campo: c, x: 1, y, largura: 38, altura: 5 });
  await api.post("/modelos-etiqueta", { nome: "Gôndola", config: {
    padrao: "personalizado", altura_mm: 40, largura_mm: 40, pagina: "a4", colunas: 1, linhas: 1, margem_superior_mm: 0, margem_lateral_mm: 0, passo_horizontal_mm: 0, passo_vertical_mm: 0,
    fonte: "helvetica", fonte_pt: 8, campos: [campo("nome", 1), campo("lote", 7), campo("validade", 13), campo("valor", 19)],
  } });
  const contagem = await api.post("/contagens", { nome: "Corredor do Sal" });
  await api.post(`/contagens/${contagem.id}/leituras`, { item_id: sal.id, quantidade: "9", chave: `desf-${Date.now()}-${info.project.name}` });
  const saldo = async () => Number((await api.get(`/produtos/${sal.id}`)).lojas.find((l: { loja_id: string }) => l.loja_id === loja).atual);

  await entrar(page, api.email, { exato: true, titulo: "Dona", aguardarSaida: true });

  await page.goto(`/estoque/contagens/${contagem.id}`);
  await expect(page.getByTestId("contagem-item")).toContainText("−1");
  await page.getByTestId("contagem-fechar").click();
  await page.getByRole("dialog").getByRole("button", { name: "Fechar contagem" }).click();
  await expect(page.getByTestId("contagem-status")).toHaveText("Fechada");
  expect(await saldo()).toBe(9);
  await page.getByTestId("contagem-desfazer").click();
  await page.getByRole("dialog").getByRole("button", { name: "Desfazer contagem" }).click();
  await expect(page.getByTestId("contagem-status")).toHaveText("Desfeita");
  await expect(page.getByTestId("contagem-desfazer")).toHaveCount(0);
  expect(await saldo()).toBe(10);

  await page.goto("/estoque/lotes");
  await page.getByRole("button", { name: "Todos", exact: true }).click();
  await expect(page.getByTestId("lote-vencer")).toHaveCount(2);
  await page.getByRole("button", { name: "Mais ações" }).click();
  await page.getByRole("button", { name: "Selecionar para etiquetar" }).click();
  // nenhum lote vem marcado
  await expect(page.getByTestId("etiquetar-lotes-selecionados")).toBeDisabled();
  await page.getByRole("checkbox", { name: /Selecionar lote L-A / }).check();
  await page.getByRole("checkbox", { name: /Selecionar lote L-B / }).check();
  await page.getByTestId("etiquetar-lotes-selecionados").click();
  const imprimir = page.getByTestId("imprimir-etiqueta-lotes");
  await expect(imprimir).toHaveText("Imprimir 2 etiquetas");
  await expect(imprimir).toBeEnabled();
});

test("girar o aparelho com o envio em andamento não repete o lançamento nem pergunta ao sair", async ({ page, request }, info) => {
  test.skip(!perfil(info).celular, "teste exclusivo da vista de celular (CEL-12)");
  test.setTimeout(TEMPO.fluxoLongo);

  const api = await empresaPorApi(request, { prefixo: "estenvio", empresa: "Alpha Envio", nome: "Dona Envio", base }, info);
  const loja = (await api.get("/lojas"))[0].id as string;
  await api.post("/lojas", { nome: "Zona Sul Envio" });
  const unidade = (await api.get("/unidades"))[0].id as string;
  const oleo = await api.post("/produtos", { nome: "Óleo de Soja 900 ml", codigo: "OLE-ENVIO-1", unidade_id: unidade, custo: "5,00", valor_venda: "9,00", lojas: [{ loja_id: loja, atual: "20" }] });
  const saldo = async () => Number((await api.get(`/produtos/${oleo.id}`)).lojas.find((l: { loja_id: string }) => l.loja_id === loja).atual);
  await entrar(page, api.email, { exato: true, titulo: "Dona", aguardarSaida: true });
  const emPe = page.viewportSize()!;

  // confirma com o pedido preso, deita o aparelho (vista de tablet), confere o botão travado e só então solta
  const girarDuranteOEnvio = async (caminho: string, doc: "ajuste" | "transferencia", aviso: RegExp) => {
    const pedidos = contarRequisicoes(page, "POST", caminho);
    const preso = await segurarRequisicao(page, caminho);
    try {
      await page.getByTestId(`salvar-${doc}`).click();
      await page.getByTestId(`folha-confirmar-${doc}`).getByTestId(`confirmar-${doc}`).click();
      await expect.poll(preso.chegaram).toBe(1);
      await page.setViewportSize({ width: 844, height: 390 });
      await expect(page.getByTestId("folha-confirmar-" + doc)).toHaveCount(0);
      await expect.soft(page.getByTestId(`salvar-${doc}`)).toBeDisabled();
    } finally {
      preso.liberar();
    }
    await expect(page.getByText(aviso)).toBeVisible();
    await expect(page).toHaveURL(new RegExp(`/estoque/${doc === "ajuste" ? "ajustes" : "transferencias"}$`));
    await expect(page.getByText("Sair sem salvar?")).toHaveCount(0);
    expect(pedidos).toHaveLength(1);
    await page.setViewportSize(emPe);
  };

  // ajuste de entrada
  await page.goto(`/estoque/ajustes/novo?item=${oleo.id}&qtd=2`);
  await page.getByLabel("Observações", { exact: true }).fill("Entrada conferida");
  await girarDuranteOEnvio("/v1/ajustes-estoque", "ajuste", /Ajuste nº \d+ salvo/);
  expect((await api.get("/ajustes-estoque")).total).toBe(1);
  expect(await saldo()).toBe(22);

  // perda: saída com motivo, o caminho sem chave de idempotência
  await page.goto(`/estoque/ajustes/novo?item=${oleo.id}&qtd=3&tipo=saida`);
  await page.getByLabel("Motivo da perda (opcional)").selectOption({ label: "Vencimento" });
  await girarDuranteOEnvio("/v1/ajustes-estoque/perdas", "ajuste", /Ajuste nº \d+ salvo/);
  expect((await api.get("/ajustes-estoque")).total).toBe(2);
  expect(await saldo()).toBe(19);

  // transferência
  await page.goto("/estoque/transferencias/nova");
  await page.getByTestId("est-ler-codigo").click();
  const campo = page.getByRole("textbox", { name: "Digitar o código" });
  await campo.fill("OLE-ENVIO-1");
  await campo.press("Enter");
  await expect(page.getByRole("group", { name: "Quantidade de Óleo de Soja 900 ml" })).toBeVisible();
  await girarDuranteOEnvio("/v1/transferencias", "transferencia", /Transferência nº \d+ salva/);
  expect((await api.get("/transferencias")).total).toBe(1);
  expect(await saldo()).toBe(18);
});

test("ajuste que termina de salvar depois da saída não descarta o que foi digitado em outra tela", async ({ page, request }, info) => {
  test.skip(!perfil(info).celular, "teste exclusivo da vista de celular (CEL-12)");
  test.setTimeout(TEMPO.fluxoLongo);

  const api = await empresaPorApi(request, { prefixo: "estsaida", empresa: "Alpha Saída", nome: "Dona Saída", base }, info);
  const loja = (await api.get("/lojas"))[0].id as string;
  await api.post("/lojas", { nome: "Zona Sul Saída" });
  const unidade = (await api.get("/unidades"))[0].id as string;
  const fuba = await api.post("/produtos", { nome: "Fubá Mimoso 1 kg", codigo: "FUB-SAIDA-1", unidade_id: unidade, custo: "3,00", valor_venda: "6,00", lojas: [{ loja_id: loja, atual: "4" }] });
  await entrar(page, api.email, { exato: true, titulo: "Dona", aguardarSaida: true });

  await page.goto(`/estoque/ajustes/novo?item=${fuba.id}&qtd=2`);
  await page.getByLabel("Observações", { exact: true }).fill("Entrada conferida");
  const preso = await segurarRequisicao(page, "/v1/ajustes-estoque");
  const observacoes = page.getByRole("textbox", { name: "Observações" });
  const continuar = page.getByRole("button", { name: "Continuar editando", exact: true });
  try {
    await page.getByTestId("salvar-ajuste").click();
    await page.getByTestId("folha-confirmar-ajuste").getByTestId("confirmar-ajuste").click();
    await expect.poll(preso.chegaram).toBe(1);

    // com o envio preso, a pessoa gira o aparelho, sai do ajuste e começa uma transferência
    await page.setViewportSize({ width: 844, height: 390 });
    await page.locator("a.back:visible").first().click();
    await page.getByRole("button", { name: "Sair sem salvar", exact: true }).click();
    await expect(page).toHaveURL(/\/estoque\/ajustes$/);
    await page.getByTestId("menu-gaveta").click(); // a gaveta abre no módulo da tela atual
    await gavetaDoMenu(page).getByRole("link", { name: "Transferências", exact: true }).click();
    await page.locator('a[href="/estoque/transferencias/nova"]:visible').first().click();
    await observacoes.fill("Reposição da Zona Sul");
  } finally {
    preso.liberar();
  }

  // o ajuste foi gravado, e a tela atual pergunta antes de sair
  await expect(continuar).toBeVisible();
  await continuar.click();
  await expect(continuar).toHaveCount(0);
  await expect(page).toHaveURL(/\/estoque\/transferencias\/nova$/);
  await expect(observacoes).toHaveValue("Reposição da Zona Sul");
  expect((await api.get("/ajustes-estoque")).total).toBe(1);
});
