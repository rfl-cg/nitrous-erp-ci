// CEL-11: recebimento de mercadoria pela câmera no celular (360 px e 390 px, claro e escuro).
// Cobre: leitor por câmera simulada, trava de repetição, código de embalagem (caixa), código digitado, quantidade digitada,
// código desconhecido, contador de produtos (não unidades), lote e validade com erro focado no campo, avaria de item
// zerado preservada na observação + foto anexada à compra, conferência cega (sem expor pedido em texto, contador ou nome
// acessível), recebimento parcial, alçada/aprovação com aprovador distinto, rotação para paisagem >= 768 px mantendo
// contagem + notas + fotos + etapa Conferir, rascunho isolado por compra, descarte seguro no Voltar, estado sem conexão
// e permissões.
import { expect, test, type Page } from "@playwright/test";
import { DIA_FISCAL, MEIO_DIA_FISCAL } from "./datas";
import { API_BASE as base } from "./helpers/ambiente";
import { empresaPorApi } from "./helpers/api-empresa";
import { apiLogada, entrar, SENHA } from "./helpers/empresa";
import { aplicarTema, semRolagemLateral, verificaLayout } from "./helpers/layout";
import { gtin, simularCamera } from "./helpers/leitor";
import { contextoDoPerfil, perfil } from "./helpers/perfil";
import { TEMPO } from "./helpers/tempos";

// PNG 1×1 válido em memória para anexar foto de avaria sem arquivo externo
const PNG_1X1 = Buffer.from(
  "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII=",
  "base64",
);

const lerPelaCamera = (page: Page, codigo: string) =>
  page.evaluate((c) => {
    (window as unknown as { __leituras: string[] }).__leituras.push(c);
  }, codigo);

test("recebimento pela câmera no celular: leitura, caixa, código digitado, desconhecido, lote focado, avaria em item zerado com foto, parcial, rotação 844×390 e rascunho isolado", async ({ browser, request }, info) => {
  test.skip(!perfil(info).celular, "CEL-11: vista exclusiva do celular");
  test.setTimeout(TEMPO.fluxoMuitoLongo);

  const api = await empresaPorApi(request, { prefixo: "cel11cam", empresa: "Receber Câmera E2E", nome: "Dono Câmera", base }, info);
  const lojas = await api.get("/lojas");
  const unidades = await api.get("/unidades");
  const un = unidades.find((u: { sigla: string }) => u.sigla === "UN") ?? unidades[0];

  const eanArroz = gtin("789110011001");
  const eanCaixaArroz = gtin("789110011002");
  const eanFeijao = gtin("789110011003");
  const eanLote = gtin("789110011004");
  const eanAcucar = gtin("789110011005");
  const eanDesconhecido = gtin("789110011099");

  const arroz = await api.post("/produtos", {
    nome: "Arroz Tipo 1 Pacote Econômico 5 kg Seleção Especial",
    unidade_id: un.id,
    codigo_barras: eanArroz,
    custo: "20,00",
    despesas_acessorias: "0",
    lojas: [{ loja_id: lojas[0].id, minimo: "0", maximo: "0", atual: "0" }],
  });
  await api.post(`/produtos/${arroz.id}/embalagens`, {
    nome: "Fardo com 6",
    sigla: "FD6",
    fator: "6",
    codigo_barras: eanCaixaArroz,
    uso: "ambos",
  });
  const feijao = await api.post("/produtos", {
    nome: "Feijão Carioca 1 kg",
    unidade_id: un.id,
    codigo_barras: eanFeijao,
    custo: "8,00",
    despesas_acessorias: "0",
    lojas: [{ loja_id: lojas[0].id, minimo: "0", maximo: "0", atual: "0" }],
  });
  const prodLote = await api.post("/produtos", {
    nome: "Leite Integral UHT 1 L",
    unidade_id: un.id,
    codigo_barras: eanLote,
    controle_lote: { ativo: true, alerta_dias: 30, saida: "fefo", vencido: "bloquear", validade_obrigatoria: true },
    custo: "5,00",
    despesas_acessorias: "0",
    lojas: [{ loja_id: lojas[0].id, minimo: "0", maximo: "0", atual: "0" }],
  });
  const acucar = await api.post("/produtos", {
    nome: "Açúcar Cristal 1 kg",
    unidade_id: un.id,
    codigo_barras: eanAcucar,
    custo: "4,00",
    despesas_acessorias: "0",
    lojas: [{ loja_id: lojas[0].id, minimo: "0", maximo: "0", atual: "0" }],
  });
  const fotoArroz = await request.post(`${base}/v1/produtos/${arroz.id}/fotos`, { headers: api.cabecalho, multipart: { arquivo: { name: "arroz.png", mimeType: "image/png", buffer: PNG_1X1 } } });
  expect(fotoArroz.ok(), await fotoArroz.text()).toBeTruthy();
  const forn = await api.post("/fornecedores", {
    tipo_pessoa: "PJ",
    nome: "Distribuidora Atacadista Boa Safra de Alimentos Ltda",
    razao_social: "Distribuidora Atacadista Boa Safra de Alimentos Ltda",
    documento: "04221987000125",
    email: "boasafra@nitrous.test",
  });
  const sits = await api.get("/situacoes-compra");

  const compra1 = await api.post("/compras-produtos", {
    fornecedor_id: forn.id,
    data_emissao: DIA_FISCAL,
    situacao_id: sits[0].id,
    itens: [
      { item_id: arroz.id, quantidade: "10", custo_unit: "20,00" },
      { item_id: feijao.id, quantidade: "4", custo_unit: "8,00" },
      { item_id: prodLote.id, quantidade: "2", custo_unit: "5,00" },
      { item_id: acucar.id, quantidade: "3", custo_unit: "4,00" },
    ],
  });
  const compra2 = await api.post("/compras-produtos", {
    fornecedor_id: forn.id,
    data_emissao: DIA_FISCAL,
    situacao_id: sits[0].id,
    itens: [{ item_id: feijao.id, quantidade: "5", custo_unit: "8,00" }],
  });

  const ctx = await contextoDoPerfil(browser, info);
  await ctx.addInitScript(simularCamera);
  const page = await ctx.newPage();

  try {
    await entrar(page, api.email, { exato: true, aguardarSaida: true });
    await page.clock.setFixedTime(MEIO_DIA_FISCAL);

    // Estado sem conexão ao abrir o recebimento
    const rotaRec = new RegExp(`/v1/compras-produtos/${compra1.id}/recebimento$`);
    await page.goto(`/estoque/compras-produtos?compra=${compra1.id}`);
    await expect(page.getByTestId("compra-pagina-celular")).toBeVisible();
    await page.route(rotaRec, (rota) => rota.abort("internetdisconnected"));
    await page.getByTestId("receber-compra").click();
    await expect(page.getByText("Sem conexão com a internet")).toBeVisible({ timeout: 15_000 });
    await page.unroute(rotaRec);
    await page.getByRole("button", { name: "Tentar novamente", exact: true }).click();

    const tela = page.getByTestId("recebimento-celular");
    await expect(tela).toBeVisible();
    await expect(tela.getByRole("heading", { name: /Recebimento da compra nº\s+1/ })).toBeVisible();
    await expect(tela.getByTestId("cel-leitor")).toHaveAttribute("data-fase", "lendo");
    await expect(tela.getByTestId("cel-leitor-video")).toBeVisible();
    // Contador por PRODUTOS (4 produtos, não 19 unidades)
    await expect(tela.getByTestId("rodape-tarefa")).toContainText("Produtos conferidos");
    await expect(tela.getByTestId("rodape-tarefa")).toContainText("0 de 4");

    // 1) Leitura pela câmera: soma 1 e ignora leitura duplicada dentro da trava de 2 s
    await lerPelaCamera(page, eanArroz);
    await expect(tela.getByTestId("recebido-1")).toHaveValue("1");
    await expect(tela.getByTestId("rec-ultimo-lido")).toContainText("Arroz Tipo 1");
    await expect(tela.getByTestId("rodape-tarefa")).toContainText("1 de 4");
    await lerPelaCamera(page, eanArroz);
    await expect.poll(async () => page.evaluate(() => (window as unknown as { __leituras: string[] }).__leituras.length)).toBe(0);
    await expect(tela.getByTestId("recebido-1")).toHaveValue("1");

    // Com a foto ampliada a câmera para: o código ao alcance dela não soma por trás do visor
    await tela.getByRole("button", { name: /^Ampliar a foto de Arroz/ }).first().click();
    const visor = page.getByTestId("visor-foto");
    await expect(visor).toBeVisible();
    await lerPelaCamera(page, eanFeijao);
    await page.evaluate(() => new Promise((pronto) => setTimeout(pronto, 1500)));
    await expect(tela.getByTestId("recebido-2")).toHaveValue("");
    await page.evaluate(() => {
      (window as unknown as { __leituras: string[] }).__leituras.length = 0;
    });
    for (const tema of ["light", "dark"] as const) {
      await aplicarTema(page, tema);
      const vp = page.viewportSize()!;
      for (const width of [390, 360]) {
        await page.setViewportSize({ width, height: vp.height });
        await page.screenshot({ path: `test-results/telas/cel76-${info.project.name}-recebimento-visor-${width}-${tema}.png` });
      }
      await page.setViewportSize(vp);
    }
    await aplicarTema(page, "light");
    await page.keyboard.press("Escape");
    await expect(visor).toHaveCount(0);
    await expect(tela.getByTestId("cel-leitor")).toHaveAttribute("data-fase", "lendo");

    // 2) Código da embalagem (FD6 com 6 unidades) soma 6 -> total 7; contador segue 1 produto de 4
    await lerPelaCamera(page, eanCaixaArroz);
    await expect(tela.getByTestId("recebido-1")).toHaveValue("7");
    await expect(tela.getByTestId("rec-feedback")).toContainText("FD6");
    await expect(tela.getByTestId("rodape-tarefa")).toContainText("1 de 4");

    // 3) Código desconhecido avisa claramente, limpa o campo e não soma nada
    await lerPelaCamera(page, eanDesconhecido);
    await expect(tela.getByTestId("rec-feedback")).toContainText("não está entre os itens a receber");
    await expect(tela.getByTestId("recebido-1")).toHaveValue("7");

    // 4) Código digitado (alternativa sem câmera) soma 1 no feijão + quantidade digitada para 4
    await tela.getByTestId("leitor-codigo").fill(eanFeijao);
    await tela.getByRole("button", { name: "Ler código", exact: true }).click();
    await expect(tela.getByTestId("recebido-2")).toHaveValue("1");
    await tela.getByTestId("recebido-2").fill("4");

    // 5) Produto com lote: digita 2 mas deixa o lote vazio para conferir foco no campo de lote; açúcar fica em 0
    await tela.getByTestId("recebido-3").fill("2");
    await expect(tela.getByTestId("rodape-tarefa")).toContainText("3 de 4");

    // Layout claro, escuro e 200 % na etapa Contar
    for (const tema of ["light", "dark"] as const) {
      await aplicarTema(page, tema);
      await verificaLayout(page);
      await semRolagemLateral(page, { referencia: "dispositivo", tolerancia: 1 });
    }
    await aplicarTema(page, "light");
    await page.evaluate(() => {
      document.documentElement.style.fontSize = "200%";
    });
    await semRolagemLateral(page, { referencia: "dispositivo", tolerancia: 1 });
    await page.evaluate(() => {
      document.documentElement.style.fontSize = "";
    });

    // Rascunho salvo no sessionStorage da compra 1
    const temRascunho1 = await page.evaluate((id) => {
      for (let i = 0; i < sessionStorage.length; i++) {
        if (sessionStorage.key(i)?.endsWith(`:${id}`)) return true;
      }
      return false;
    }, compra1.id);
    expect(temRascunho1).toBe(true);

    // Voltar acidental com contagem em andamento pergunta antes de descartar; cancelar mantém a contagem
    await tela.getByRole("button", { name: "Voltar", exact: true }).click();
    await expect(page.getByText("Sair sem salvar?")).toBeVisible();
    await page.getByRole("button", { name: "Continuar editando", exact: true }).click();
    await expect(tela.getByTestId("recebido-1")).toHaveValue("7");

    // 6) Etapa Conferir: Arroz (−3) e Açúcar (−3) em divergentes; Feijão e Leite sem divergência
    await tela.getByTestId("conferir-itens").click();
    await expect(tela.getByTestId("conferencia-resultado")).toBeVisible();
    await expect(tela.getByRole("heading", { name: "Conferência de recebimento" })).toBeVisible();
    await expect(tela.getByTestId("divergencia-1")).toHaveAttribute("data-situacao", "falta");
    await expect(tela.getByTestId("divergencia-1")).toContainText(/Divergência\s*− 3/);
    await expect(tela.getByTestId("divergencia-2")).toHaveAttribute("data-situacao", "ok");
    await expect(tela.getByTestId("divergencia-4")).toHaveAttribute("data-situacao", "falta");
    await expect(tela.getByTestId("saldo-pendente-card")).toContainText("Compra aberta com 6 unidades");

    // Avaria no item ZERADO (Açúcar, ordem 4) + foto + nota fiscal
    await tela.getByLabel("Produto com avaria").selectOption("4");
    await tela.getByTestId("avaria-conferencia").fill("3 pacotes rasgados e recusados");
    await tela.getByTestId("foto-avaria-input").setInputFiles({
      name: "avaria-acucar.png",
      mimeType: "image/png",
      buffer: PNG_1X1,
    });
    await expect(tela.getByTestId("lista-fotos-avaria")).toContainText("avaria-acucar.png");
    await tela.getByText("Nota fiscal e observação").click();
    await tela.getByLabel("Nota fiscal desta entrega").fill("99887");

    // 7) Rotação do celular para paisagem >= 768 px (844×390) e volta mantém etapa Conferir, contagem, notas e fotos
    const vpOriginal = page.viewportSize()!;
    await page.setViewportSize({ width: 844, height: 390 });
    await expect(tela.getByTestId("conferencia-resultado")).toBeVisible();
    await expect(tela.getByTestId("avaria-conferencia")).toHaveValue("3 pacotes rasgados e recusados");
    await expect(tela.getByTestId("lista-fotos-avaria")).toContainText("avaria-acucar.png");
    await expect(tela.getByLabel("Nota fiscal desta entrega")).toHaveValue("99887");
    await page.setViewportSize(vpOriginal);
    await expect(tela.getByTestId("conferencia-resultado")).toBeVisible();
    await expect(tela.getByTestId("avaria-conferencia")).toHaveValue("3 pacotes rasgados e recusados");
    await expect(tela.getByTestId("lista-fotos-avaria")).toContainText("avaria-acucar.png");

    // Layout claro e escuro na etapa Conferir
    for (const tema of ["light", "dark"] as const) {
      await aplicarTema(page, tema);
      await verificaLayout(page);
      await semRolagemLateral(page, { referencia: "dispositivo", tolerancia: 1 });
    }
    await aplicarTema(page, "light");

    // 8) Registrar sem informar lote volta à etapa Contar, destaca E FOCA o campo de lote (não a quantidade)
    const registrarBtn = tela.getByTestId("confirmar-recebimento");
    await expect(registrarBtn).not.toHaveAttribute("aria-disabled", "true");
    await registrarBtn.click();
    const campoLote = tela.getByLabel("Lote de Leite Integral UHT 1 L", { exact: true });
    await expect(campoLote).toBeVisible();
    await expect(campoLote).toHaveAttribute("aria-invalid", "true");
    await expect(campoLote).toBeFocused();

    // Preenche lote e validade e conclui a entrada
    await campoLote.fill("LT2026A");
    await tela.getByLabel("Validade do lote de Leite Integral UHT 1 L").fill("2027-06-30");
    await tela.getByTestId("conferir-itens").click();
    await expect(tela.getByTestId("confirmar-recebimento")).not.toHaveAttribute("aria-disabled", "true");
    await tela.getByTestId("confirmar-recebimento").click();

    await expect(tela.getByTestId("recebimento-feito")).toContainText("Recebimento nº 1 registrado");
    await expect(tela.getByTestId("recebimento-feito")).toContainText("1 foto de avaria anexada à compra");
    await expect(tela.getByTestId("recebimento-feito")).toContainText("Arroz Tipo 1");
    await expect(tela.getByTestId("recebimento-feito")).toContainText("LT2026A");
    await expect(tela.getByTestId("recebimento-feito")).toContainText("3 pacotes rasgados e recusados");
    await tela.getByTestId("recebimento-fechar").click();

    // Estoque, avaria do item zerado na observação e anexos conferidos na API; compra segue parcial
    expect(Number((await api.get(`/produtos/${arroz.id}`)).lojas[0].atual)).toBe(7);
    expect(Number((await api.get(`/produtos/${feijao.id}`)).lojas[0].atual)).toBe(4);
    expect(Number((await api.get(`/produtos/${prodLote.id}`)).lojas[0].atual)).toBe(2);
    expect(Number((await api.get(`/produtos/${acucar.id}`)).lojas[0].atual)).toBe(0);
    expect((await api.get(`/compras-produtos/${compra1.id}`)).recebimento).toBe("em_parte");
    const recebimentos = await api.get(`/compras-produtos/${compra1.id}/recebimentos`);
    expect(recebimentos[0].observacao).toContain("Avaria em Açúcar Cristal 1 kg: 3 pacotes rasgados e recusados");
    expect(recebimentos[0].nfe_numero).toBe("99887");
    const anexos = await api.get(`/anexos?entidade=compra&entidade_id=${compra1.id}`);
    expect(anexos.length).toBeGreaterThanOrEqual(1);
    await expect(page.getByTestId("recebimentos-da-compra")).toContainText("3 pacotes rasgados e recusados");

    // Compra 2 abre limpa (zero itens preenchidos)
    await page.goto(`/estoque/compras-produtos?compra=${compra2.id}`);
    await page.getByTestId("receber-compra").click();
    await expect(page.getByTestId("recebido-1")).toHaveValue("");
  } finally {
    await ctx.close();
  }
});

test("recebimento no celular: conferência cega pela câmera sem vazar pedido, alçada com aprovador distinto e permissões", async ({ browser, request }, info) => {
  test.skip(!perfil(info).celular, "CEL-11: vista exclusiva do celular");
  test.setTimeout(TEMPO.fluxoMuitoLongo);

  const api = await empresaPorApi(request, { prefixo: "cel11cega", empresa: "Cega Câmera E2E", nome: "Dono Cega", base }, info);
  const lojas = await api.get("/lojas");
  const unidades = await api.get("/unidades");
  const un = unidades.find((u: { sigla: string }) => u.sigla === "UN") ?? unidades[0];
  const ean = gtin("789110022001");
  const prod = await api.post("/produtos", {
    nome: "Café Torrado 500 g",
    unidade_id: un.id,
    codigo_barras: ean,
    custo: "15,00",
    despesas_acessorias: "0",
    lojas: [{ loja_id: lojas[0].id, minimo: "0", maximo: "0", atual: "0" }],
  });
  const forn = await api.post("/fornecedores", {
    tipo_pessoa: "PJ",
    nome: "Torrefação E2E",
    razao_social: "Torrefação E2E Ltda",
    documento: "11444777000161",
    email: "torrefacao@nitrous.test",
  });
  const sits = await api.get("/situacoes-compra");
  const compra = await api.post("/compras-produtos", {
    fornecedor_id: forn.id,
    data_emissao: DIA_FISCAL,
    situacao_id: sits[0].id,
    itens: [{ item_id: prod.id, quantidade: "27", custo_unit: "15,00" }],
  });

  // Liga conferência cega na loja e alçada de compra em R$ 100 (compra é R$ 405)
  const cfg = await api.get("/estoque/configuracoes");
  await api.put("/estoque/configuracoes", { ...cfg, conferencia_cega_lojas: [lojas[0].id] });
  await api.put("/config/alcada", { versao: "0001-01-01T00:00:00Z", tipo: "compra", limite: "100", ativo: true });

  // Cria usuário somente leitura de compras (sem estoque.compras.editar) e aprovador distinto
  const grupoVer = await api.post("/grupos-acesso", {
    nome: "Só ver compras",
    permissoes: ["estoque.compras.ver"],
  });
  const emailVer = `ver.${api.email}`;
  await api.post("/funcionarios", {
    nome: "Consulta Compras",
    email: emailVer,
    lojas: [lojas[0].id],
    acesso: { permitir: true, grupo_id: grupoVer.id, senha: SENHA },
  });

  const grupoAprova = await api.post("/grupos-acesso", {
    nome: "Aprova compras",
    permissoes: ["estoque.compras.ver", "alcada.ver", "alcada.aprovar"],
  });
  const emailAprova = `aprova.${api.email}`;
  await api.post("/funcionarios", {
    nome: "Aprova Compras",
    email: emailAprova,
    lojas: [lojas[0].id],
    acesso: { permitir: true, grupo_id: grupoAprova.id, senha: SENHA },
  });

  // 1) Usuário sem permissão de editar compra não vê o botão Receber
  const ctxVer = await contextoDoPerfil(browser, info);
  try {
    const pVer = await ctxVer.newPage();
    await entrar(pVer, emailVer, { exato: true, aguardarSaida: true });
    await pVer.clock.setFixedTime(MEIO_DIA_FISCAL);
    await pVer.goto(`/estoque/compras-produtos?compra=${compra.id}`);
    await expect(pVer.getByTestId("compra-pagina-celular")).toBeVisible();
    await expect(pVer.getByTestId("receber-compra")).toHaveCount(0);
  } finally {
    await ctxVer.close();
  }

  // 2) Dono abre em conferência cega pela câmera: quantidade 27 e total esperado nunca aparecem em texto, contador ou aria-label
  const ctx = await contextoDoPerfil(browser, info);
  await ctx.addInitScript(simularCamera);
  const page = await ctx.newPage();
  try {
    await entrar(page, api.email, { exato: true, aguardarSaida: true });
    await page.clock.setFixedTime(MEIO_DIA_FISCAL);
    await page.goto(`/estoque/compras-produtos?compra=${compra.id}`);
    await page.getByTestId("receber-compra").click();

    const tela = page.getByTestId("recebimento-celular");
    await expect(tela.getByTestId("rec-aviso-cega")).toBeVisible();
    await expect(tela.getByTestId("rodape-tarefa")).toContainText("Produtos contados");
    await expect(tela.getByTestId("rodape-tarefa")).not.toContainText(" de ");
    await expect(tela).not.toContainText("27");
    const ariaTextos = await tela.evaluate((el) =>
      Array.from(el.querySelectorAll("[aria-label]"))
        .map((n) => n.getAttribute("aria-label") ?? "")
        .join(" "),
    );
    expect(ariaTextos).not.toContain("27");

    // Lê 1 pela câmera (contador mostra 1 produto sem total) e completa para 25
    await lerPelaCamera(page, ean);
    await expect(tela.getByTestId("contado-1")).toHaveValue("1");
    await expect(tela.getByTestId("rodape-tarefa")).toContainText("1");
    await expect(tela.getByTestId("rodape-tarefa")).not.toContainText(" de ");
    await tela.getByTestId("contado-1").fill("25");

    // Confirma contagem -> Conferir mostra divergência −2 e caixa de alçada (AprovacaoCaixa)
    const confirmarBtn = tela.getByTestId("confirmar-contagem");
    await expect(confirmarBtn).not.toHaveAttribute("aria-disabled", "true");
    await confirmarBtn.click();
    await expect(tela.getByTestId("divergencia-1")).toContainText(/Divergência\s*− 2/);
    await expect(tela.getByTestId("aprovacao-caixa")).toBeVisible();

    // Solicita aprovação: quem pediu não aprova; segundo usuário aprova e a entrada libera
    await tela.getByTestId("solicitar-aprovacao").click();
    await expect(tela.getByTestId("aprovacao-badge")).toContainText("Aguardando aprovação");
    await expect(tela.getByTestId("aprovar")).toHaveCount(0);

    const outro = await apiLogada(request, emailAprova);
    const sit = await outro.get(`/aprovacoes/situacao?tipo=compra&alvo_id=${compra.id}`);
    await outro.post(`/aprovacoes/${sit.aprovacao.id}/aprovar`, {});

    await page.reload();
    await page.getByTestId("receber-compra").click();
    // O rascunho em sessionStorage manteve a etapa Conferir e a contagem de 25
    await expect(tela.getByTestId("conferencia-resultado")).toBeVisible();
    await expect(tela.getByTestId("aprovacao-badge")).toContainText("Aprovada");

    const lancarBtn = tela.getByTestId("lancar-contagem");
    await expect(lancarBtn).not.toHaveAttribute("aria-disabled", "true");
    await lancarBtn.click();
    await expect(tela.getByTestId("recebimento-feito")).toContainText("Recebimento nº 1 registrado");
    await tela.getByTestId("recebimento-fechar").click();
    expect(Number((await api.get(`/produtos/${prod.id}`)).lojas[0].atual)).toBe(25);
  } finally {
    await ctx.close();
  }
});
