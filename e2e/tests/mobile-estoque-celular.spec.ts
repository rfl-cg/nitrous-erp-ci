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
